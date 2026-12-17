package com.github.oboo.moho.internal.droidvpn

import android.app.Activity
import android.app.ActivityManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ActivityNotFoundException
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.drawable.Icon
import android.net.LocalSocket
import android.net.LocalSocketAddress
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Message
import android.os.Messenger
import android.os.ParcelFileDescriptor
import android.os.PowerManager
import android.os.RemoteException
import android.os.SystemClock
import android.provider.Settings
import android.util.Log
import dev.mygo.*
import java.io.ByteArrayOutputStream
import java.io.DataInputStream
import java.io.File
import java.io.IOException
import java.text.Collator
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit

// Android's side of taking the device over: VpnService gives the core its TUN
// descriptor. The service and the core it runs are in a process of their own,
// ":vpn", as the Flutter app's were (BowelVpnService.kt); Go, in the main
// process, says what to run and talks to the core itself (Link.kt). What the
// system asks of the VPN with no window open (the tile, always-on, a restart,
// the phone's start) starts Go with none and goes to it as an event.

private const val TAG = "droidvpn"

fun makeVPN(): VPN = AndroidVPN()

private const val ACTION_CAPTIVE_PORTAL_SIGN_IN = "android.net.conn.CAPTIVE_PORTAL" // ConnectivityManager's

// The AOSP app and the one in Google's network modules, only for a phone
// where the lookup finds nothing: a vendor's system that hides the app from
// others or has it turned off, or one that fails the lookup. The VPN takes
// a package by name even when this app can't see it, and the system passes
// over one the phone doesn't have.
private val CAPTIVE_PORTAL_FALLBACK = listOf("com.android.captiveportallogin", "com.google.android.captiveportallogin")

// captivePortalApps is the system's app for signing in to a Wi-Fi network (a
// hotel's, an airport's), which the VPN always leaves out (#529). The system
// checks the network itself, outside any VPN, and opens this app when the
// network asks for a sign-in: through the VPN the page doesn't load, as the
// network lets nothing out before the sign-in, and Bowel's DNS answers with
// addresses only the core knows.
//
// They are the system apps that take the intent the system opens the page
// with (<queries> in the manifest lets this app see them): only system apps,
// as any app can say it takes it, and not one with an icon on the launcher,
// such as a browser on some phones, whose every page would then leave the
// VPN too.
internal fun captivePortalApps(pm: PackageManager): List<String> {
    val found = try {
        pm.queryIntentActivities(Intent(ACTION_CAPTIVE_PORTAL_SIGN_IN), PackageManager.MATCH_SYSTEM_ONLY)
            .map { it.activityInfo.packageName }
            .distinct()
            .filter { pm.getLaunchIntentForPackage(it) == null && pm.getLeanbackLaunchIntentForPackage(it) == null }
    } catch (e: Exception) {
        Log.w(TAG, "captive portal apps: $e")
        emptyList()
    }
    return found.ifEmpty { CAPTIVE_PORTAL_FALLBACK }
}

// The VPN's notification (the speeds, the mode, Disconnect) shows only with
// the permission from Android 13 on, which the Flutter app asked for as its
// VPN started: so here. Only with a window to ask in; the system itself
// stops asking after two noes, and the VPN runs either way.
private fun askForNotifications() {
    val a = Native.activity ?: return
    if (Build.VERSION.SDK_INT < 33) return
    val perm = android.Manifest.permission.POST_NOTIFICATIONS
    if (a.checkSelfPermission(perm) == PackageManager.PERMISSION_GRANTED) return
    a.runOnUiThread {
        try {
            a.requestPermissions(arrayOf(perm), 0x6d7b)
        } catch (e: Exception) {
            Log.w(TAG, "asking for notifications", e)
        }
    }
}

private class AndroidVPN : VPN {
    override fun libDir(): String = Native.context.applicationInfo.nativeLibraryDir

    override fun prepare(): Boolean {
        if (VpnService.prepare(Native.context) == null) return true
        val answer = CompletableFuture<Boolean>()
        PrepareActivity.pending = answer
        val start = Intent(Native.context, PrepareActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        val window = Native.activity
        (window ?: Native.context).startActivity(start)
        // Go waits holding its apply. With no window Android may block the
        // start silently (background activity starts, Android 10+): then
        // nobody answers, and a minute is long enough to say so.
        return try {
            answer.get(if (window != null) 5L * 60 else 60L, TimeUnit.SECONDS)
        } finally {
            if (PrepareActivity.pending === answer) PrepareActivity.pending = null
        }
    }

    override fun start(o: Options, c: Core): Long {
        if (VpnService.prepare(Native.context) != null) throw IOException("the app may not be the VPN: ask first (Prepare)")
        askForNotifications()
        return VpnLink.start(Native.context, o, c)
    }

    override fun await(pid: Long): String = VpnLink.await(pid)

    override fun shut() = VpnLink.shut(Native.context)

    override fun up(): Boolean = VpnLink.up

    override fun stoppedAway(): Boolean = Away.take(Native.context)

    override fun onEvent(f: (String) -> Unit): AutoCloseable {
        Events.listen(f)
        // Turned off as Go was starting, after it last asked (stoppedAway).
        if (Away.take(Native.context)) Events.emit("off")
        return NativeCloser { Events.listen(null) }
    }

    override fun setWanted(on: Boolean, boot: Boolean) = Wanted.set(Native.context, on, boot)

    override fun alwaysOn(): Boolean = VpnLink.alwaysOn

    override fun notify(s: Status) = VpnLink.notify(Native.context, s)

    override fun setHideFromRecents(on: Boolean) {
        val am = Native.context.getSystemService(ActivityManager::class.java)
        for (t in am.appTasks) {
            try { t.setExcludeFromRecents(on) } catch (_: Exception) {}
        }
    }

    // The apps on the phone's launcher and on the TV's: many TV apps (YouTube,
    // Netflix) have only a leanback launcher entry.
    override fun apps(): List<App> {
        val pm = Native.context.packageManager
        val own = Native.context.packageName
        val collator = Collator.getInstance()
        return listOf(Intent.CATEGORY_LAUNCHER, Intent.CATEGORY_LEANBACK_LAUNCHER)
            .flatMap { pm.queryIntentActivities(Intent(Intent.ACTION_MAIN).addCategory(it), 0) }
            .map { it.activityInfo.applicationInfo }
            .filter { it.packageName != own }
            .distinctBy { it.packageName }
            .map { App(it.packageName, it.loadLabel(pm).toString()) }
            .sortedWith(compareBy(collator) { it.name })
    }

    override fun appIcon(pkg: String, size: Long): ByteArray = try {
        // An adaptive icon draws itself in the launcher's shape.
        val icon = Native.context.packageManager.getApplicationIcon(pkg)
        val px = size.toInt()
        val bmp = Bitmap.createBitmap(px, px, Bitmap.Config.ARGB_8888)
        icon.setBounds(0, 0, px, px)
        icon.draw(Canvas(bmp))
        val out = ByteArrayOutputStream()
        bmp.compress(Bitmap.CompressFormat.PNG, 100, out)
        bmp.recycle()
        out.toByteArray()
    } catch (e: Exception) {
        Log.w(TAG, "icon of $pkg: $e")
        ByteArray(0)
    }

    override fun canSee(pkg: String): Boolean = try {
        Native.context.packageManager.getPackageInfo(pkg, 0)
        true
    } catch (_: PackageManager.NameNotFoundException) {
        false
    }

    override fun keepAlive(): KeepAlive {
        val c = Native.context
        val power = c.getSystemService(PowerManager::class.java)
        return KeepAlive(
            batteryExempt = power.isIgnoringBatteryOptimizations(c.packageName),
            alwaysOn = alwaysOn(),
            autostart = AutostartScreens.forVendor(Build.MANUFACTURER).isNotEmpty(),
            vendor = Build.MANUFACTURER.lowercase(),
        )
    }

    override fun openKeepAlive(screen: String): Boolean {
        val c: Context = Native.activity ?: Native.context
        val pkg = Uri.parse("package:${c.packageName}")
        fun start(i: Intent): Boolean = try {
            if (c !is Activity) i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            c.startActivity(i)
            true
        } catch (_: ActivityNotFoundException) {
            false
        } catch (_: SecurityException) {
            false
        }
        val details = { start(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, pkg)) }
        return when (screen) {
            // The system's own dialog asks once for this app; some phones
            // leave it out, and then the list of all apps, then this app's
            // page, is where it is changed by hand.
            "battery" -> @Suppress("BatteryLife") start(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, pkg)) ||
                start(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS)) || details()
            // Started blindly rather than looked up: from Android 11
            // resolveActivity sees only what <queries> names, and an
            // explicit component needs no visibility.
            "autostart" -> AutostartScreens.forVendor(Build.MANUFACTURER).any { (p, cls) ->
                start(Intent().setComponent(ComponentName(p, cls)))
            } || details()
            "vpn" -> start(Intent(Settings.ACTION_VPN_SETTINGS))
            else -> details()
        }
    }
}

/** What the system's side asks of Go, kept until Go listens; in the main process. */
internal object Events {
    private val pending = mutableListOf<String>()
    private var listener: ((String) -> Unit)? = null

    @Synchronized fun listen(f: ((String) -> Unit)?) {
        listener = f
        if (f != null) {
            val queued = pending.toList()
            pending.clear()
            queued.forEach(f)
        }
    }

    @Synchronized fun emit(event: String) {
        val f = listener
        if (f != null) f(event) else pending += event
    }
}

/**
 * Whether the user wants the VPN on: set while it is, cleared when the user
 * turns it off, Android hands the VPN to another app, or it fails. Being
 * killed, an update or a shutdown leaves it, and that is what brings the VPN
 * back (START_STICKY, BootReceiver). The Flutter app's file, so that the
 * update from it brings the VPN back too. A file, unlike SharedPreferences,
 * is read fresh by every process.
 */
internal object Wanted {
    private fun file(c: Context) = File(c.noBackupFilesDir, "vpn.wanted")
    private fun noBoot(c: Context) = File(c.noBackupFilesDir, "vpn.noboot")

    fun get(c: Context) = file(c).exists()

    /** Whether the phone's start brings it back too. */
    fun onBoot(c: Context) = get(c) && !noBoot(c).exists()

    fun set(c: Context, on: Boolean, boot: Boolean = true) {
        try {
            if (on) file(c).writeText("1") else file(c).delete()
            if (boot) noBoot(c).delete() else noBoot(c).writeText("1")
        } catch (e: IOException) {
            Log.w(TAG, "wanted", e)
        }
    }
}

/**
 * That the VPN was turned off while the main process was not there to hear
 * of it, so that its next start takes takeover off in the settings instead
 * of bringing the VPN back.
 */
internal object Away {
    private fun file(c: Context) = File(c.noBackupFilesDir, "vpn.off")

    fun mark(c: Context) {
        try {
            file(c).writeText("1")
        } catch (e: IOException) {
            Log.w(TAG, "away", e)
        }
    }

    /** Whether it was, and forgets it. */
    fun take(c: Context): Boolean = file(c).delete()
}

/** Starts the VPN with no window: the service starts Go, which brings it up. */
internal fun startHeadless(c: Context): Boolean {
    if (VpnService.prepare(c) != null) return false // the consent needs the app's window
    val i = Intent(c, TunService::class.java).setAction(TunService.ACTION_START)
    try {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) c.startForegroundService(i) else c.startService(i)
    } catch (e: Exception) {
        // From Android 12 a start in the background may be refused.
        Log.w(TAG, "start refused", e)
        return false
    }
    return true
}

/** Asks the system's VPN consent, with nothing of its own to show. */
class PrepareActivity : Activity() {
    companion object {
        @Volatile var pending: CompletableFuture<Boolean>? = null
    }

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        // Made again (a rotation): the dialog asked before still answers,
        // to this one's onActivityResult.
        if (state != null) return
        val ask = VpnService.prepare(this)
        if (ask == null) {
            finishWith(true)
            return
        }
        try {
            startActivityForResult(ask, 1)
        } catch (e: Exception) {
            // Some TVs' and vendors' builds leave the system's dialog out
            // (com.android.vpndialogs): no way to ask, so not given.
            Log.w(TAG, "no VPN dialog", e)
            finishWith(false)
        }
    }

    @Deprecated("startActivityForResult is all a VpnService consent has")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        finishWith(resultCode == RESULT_OK)
    }

    private fun finishWith(ok: Boolean) {
        pending?.complete(ok)
        pending = null
        finish()
    }
}

/**
 * The VPN and the core on it, in ":vpn". Its state is the main thread's; the
 * thread that starts the core waits for it to end, as the core ends with the
 * thread that started it (launcher.c).
 */
class TunService : VpnService() {
    companion object {
        /** The service while its core runs; in ":vpn" only, as the rest here. */
        @Volatile var running: TunService? = null
            private set
        /** The service from onCreate to onDestroy. */
        @Volatile var instance: TunService? = null
            private set
        /** Told when the VPN goes up or down: the tile. */
        @Volatile var onChange: (() -> Unit)? = null

        const val ACTION_START = "com.github.oboo.moho.vpn.START"
        const val ACTION_STOP = "com.github.oboo.moho.vpn.STOP"
        const val ACTION_MODE = "com.github.oboo.moho.vpn.MODE"
        /** The main process's: run the core its extras name (RunRequest). */
        const val ACTION_RUN = "com.github.oboo.moho.vpn.RUN"
        const val ACTION_SHUT = "com.github.oboo.moho.vpn.SHUT"
        const val EXTRA_MODE = "mode"
        private const val CHANNEL = "vpn"
        private const val NOTIFICATION_ID = 1
        private const val TUN_SOCKET = "tunfd.sock"
        /** How long a start with no window waits for Go to bring the VPN up. */
        private const val HEADLESS_WAIT = 60_000L
        /** How long Go has to end the core once the user turned the VPN off. */
        private const val OFF_WAIT = 10_000L
        private const val STOP_GRACE = 3_000L
        private const val LAUNCH_WAIT = 10_000L
    }

    private var tun: ParcelFileDescriptor? = null
    /** The running core's, 0 with none. */
    private var pid = 0L
    private var exit = ""
    /** A core is being started, on its thread. */
    private var launching = false
    /** On the way to onDestroy. */
    private var stopping = false
    private var finished = false
    /** Asked to start while ending: start anew once gone. */
    private var again = false
    private var status: Status? = null
    private var title = ""
    private var shown = ""
    private val main = Handler(Looper.getMainLooper())
    private val giveUp = Runnable { if (pid == 0L && !launching) shut() }
    private val forceOff = Runnable {
        // Go did not turn it off: off is off all the same.
        Away.mark(this)
        shut()
    }

    // The main process, while it is there, and what waits for it.
    private var app: Messenger? = null
    private var bound = false
    private val waiting = mutableListOf<String>()
    private val own = Messenger(Handler(Looper.getMainLooper()) { receive(it); true })
    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName, service: IBinder) {
            app = Messenger(service)
            sendState()
            val events = waiting.toList()
            waiting.clear()
            events.forEach(::emit)
        }

        override fun onServiceDisconnected(name: ComponentName) {
            // The main process ended. Android starts it again for the
            // binding; until then the speeds would only stand still.
            app = null
            status = status?.let { Status("", "", it.subText, it.nextMode, it.nextLabel, it.stopLabel) }
            showStatus()
        }

        override fun onBindingDied(name: ComponentName) {
            app = null
            unbindApp()
            if (!stopping) bindApp()
        }
    }

    override fun onCreate() {
        super.onCreate()
        instance = this
    }

    private fun bindApp() {
        if (!bound) bound = bindService(Intent(this, LinkService::class.java), connection, BIND_AUTO_CREATE)
    }

    private fun unbindApp() {
        if (!bound) return
        bound = false
        app = null
        unbindService(connection)
    }

    private fun receive(m: Message) {
        when (m.what) {
            Msg.RUN -> run(RunRequest.of(m.data))
            Msg.SHUT -> shut()
            Msg.STATUS -> {
                status = statusOf(m.data)
                showStatus()
            }
        }
    }

    private fun send(what: Int, data: Bundle = Bundle()): Boolean {
        val to = app ?: return false
        return try {
            to.send(Message.obtain(null, what).apply { this.data = data; replyTo = own })
            true
        } catch (e: RemoteException) {
            false // onServiceDisconnected follows
        }
    }

    private fun sendState() {
        send(Msg.STATE, Bundle().apply {
            putLong(Msg.KEY_PID, pid)
            putBoolean(Msg.KEY_ALWAYS_ON, Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && pid != 0L && isAlwaysOn)
            putString(Msg.KEY_EXIT, exit)
        })
    }

    /** Tells Go, once the main process is there. */
    private fun emit(event: String) {
        if (send(Msg.EVENT, Bundle().apply { putString(Msg.KEY_EVENT, event) })) return
        waiting += event
        // After a few crashes Android waits up to half an hour to start the
        // main process again, and the user is waiting now: a binding made
        // anew starts it at once.
        if (bound && app == null) {
            unbindApp()
            bindApp()
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                turnOff("off")
                return START_NOT_STICKY
            }
            ACTION_SHUT -> {
                shut()
                return START_NOT_STICKY
            }
            ACTION_MODE -> {
                if (pid == 0L) {
                    if (!launching) shut()
                    return START_NOT_STICKY
                }
                intent.getStringExtra(EXTRA_MODE)?.let { emit("mode:$it") }
                return START_STICKY
            }
            ACTION_RUN -> {
                val r = RunRequest.of(intent.extras ?: Bundle())
                // Always: Android ends an app whose foreground service does
                // not come to the foreground once started as one.
                foreground(r.o.session)
                run(r)
                return if (stopping) START_NOT_STICKY else START_STICKY
            }
        }
        // Not the app's own start: the tile or the phone's start
        // (ACTION_START), the system's always-on VPN (its action, or no
        // intent), or a restart after this process was killed (no intent).
        // Only what the user wants on comes back; always-on is the user's
        // wish too.
        val alwaysOn = intent?.action == SERVICE_INTERFACE
        if (pid != 0L || launching) return START_STICKY
        if (!alwaysOn && intent?.action != ACTION_START && !Wanted.get(this)) {
            shut()
            return START_NOT_STICKY
        }
        Away.take(this) // on again since
        foreground(title.ifEmpty { applicationInfo.loadLabel(packageManager).toString() })
        if (stopping) {
            // The one before is still ending: its successor takes this.
            again = true
            return START_STICKY
        }
        emit("on") // Go starts with the binding, and answers with Msg.RUN
        bindApp()
        main.removeCallbacks(giveUp)
        main.postDelayed(giveUp, HEADLESS_WAIT)
        return START_STICKY
    }

    /** The user turned the VPN off (the tile, the notification), or the system took it (event). */
    private fun turnOff(event: String) {
        Wanted.set(this, false, !File(noBackupFilesDir, "vpn.noboot").exists())
        if (app != null) {
            // Go turns its takeover off, which ends the core and this.
            emit(event)
            main.removeCallbacks(forceOff)
            if (pid == 0L && !launching) shut() else main.postDelayed(forceOff, OFF_WAIT)
            return
        }
        Away.mark(this)
        shut()
    }

    override fun onRevoke() {
        // The user turned it off in the system's settings, or another app
        // took the VPN: off, and not back on its own. Told on a thread of
        // the system's.
        main.post { turnOff("revoked") }
    }

    private fun answer(r: RunRequest, id: Long = 0, error: String? = null, busy: Boolean = false) {
        send(Msg.STARTED, Bundle().apply {
            putLong(Msg.KEY_ID, r.id)
            putLong(Msg.KEY_PID, id)
            putString(Msg.KEY_ERROR, error)
            putBoolean(Msg.KEY_BUSY, busy)
        })
    }

    private fun run(r: RunRequest) {
        if (stopping || pid != 0L || launching) {
            answer(r, busy = true)
            return
        }
        main.removeCallbacks(giveUp)
        main.removeCallbacks(forceOff)
        Away.take(this) // on, by Go's own word
        launching = true
        exit = ""
        foreground(r.o.session)
        bindApp()
        Thread({ runCore(r) }, "bowel-core").start()
    }

    // The core's whole life, on its own thread.
    private fun runCore(r: RunRequest) {
        var device: ParcelFileDescriptor? = null
        var process: Process? = null
        try {
            device = establish(r.o)
            process = launch(r.c)
            val id = sendDescriptor(File(r.c.dir, TUN_SOCKET), device, process)
            main.post { started(r, device, id) }
        } catch (e: Exception) {
            Log.w(TAG, "the VPN did not start", e)
            process?.destroy()
            device?.close()
            main.post {
                launching = false
                whenLinked { answer(r, error = e.message ?: e.toString()) }
            }
            process?.waitFor()
            return
        }
        val code = process.waitFor()
        main.post { ended("exit status $code") }
    }

    private fun started(r: RunRequest, device: ParcelFileDescriptor, id: Long) {
        launching = false
        tun = device
        pid = id
        if (stopping) { // shut meanwhile
            endCore()
            return
        }
        running = this
        onChange?.invoke()
        if (r.o.ownerSocket.isNotEmpty() && Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            ConnectionOwners(this, File(r.o.ownerSocket)) { running === this }.start()
        }
        sendState()
        whenLinked { answer(r, id) }
    }

    // The answer to a start by an intent may be ready before the binding is.
    private fun whenLinked(then: () -> Unit) {
        val end = SystemClock.elapsedRealtime() + LAUNCH_WAIT
        val look = object : Runnable {
            override fun run() {
                if (app == null && SystemClock.elapsedRealtime() < end) {
                    main.postDelayed(this, 20)
                    return
                }
                then()
                if (pid == 0L && !launching) shut()
            }
        }
        look.run()
    }

    private fun ended(how: String) {
        pid = 0
        exit = how
        sendState()
        shut()
    }

    private fun establish(o: Options): ParcelFileDescriptor {
        val b = Builder()
            .setSession(o.session)
            .setMtu(if (o.mtu > 0) o.mtu else 1500)
            .addAddress("198.18.0.1", 30)
            .addRoute("0.0.0.0", 0)
            .addDnsServer("198.18.0.2")
            .addDisallowedApplication(packageName)
        // Out of the user's list (o.excluded), as Bowel itself is: never
        // shown there, and a list copied to another phone stays as it was.
        for (p in captivePortalApps(packageManager)) {
            try { b.addDisallowedApplication(p) } catch (_: PackageManager.NameNotFoundException) {}
        }
        for (p in o.excluded) {
            try { b.addDisallowedApplication(p) } catch (_: PackageManager.NameNotFoundException) {}
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) b.setMetered(false)
        return b.establish() ?: throw IOException("the system took the VPN permission back")
    }

    private fun launch(c: Core): Process {
        val launcher = "${applicationInfo.nativeLibraryDir}/liblauncher.so"
        File(c.dir, TUN_SOCKET).delete()
        val b = ProcessBuilder(listOf(launcher, File(c.dir, TUN_SOCKET).path, c.bin) + c.args)
            .directory(File(c.dir))
            .redirectErrorStream(true)
            .redirectOutput(File(c.log))
        val env = b.environment()
        env.clear()
        for (e in c.env) {
            val i = e.indexOf('=')
            if (i > 0) env[e.substring(0, i)] = e.substring(i + 1)
        }
        return b.start()
    }

    // The launcher listens once, and answers with its pid, the core's.
    private fun sendDescriptor(path: File, device: ParcelFileDescriptor, launcher: Process): Long {
        val end = SystemClock.elapsedRealtime() + LAUNCH_WAIT
        while (true) {
            val socket = LocalSocket()
            try {
                socket.connect(LocalSocketAddress(path.path, LocalSocketAddress.Namespace.FILESYSTEM))
                socket.soTimeout = LAUNCH_WAIT.toInt()
                socket.setFileDescriptorsForSend(arrayOf(device.fileDescriptor))
                socket.outputStream.write(1)
                return DataInputStream(socket.inputStream).readInt().toLong()
            } catch (e: IOException) {
                if (!launcher.isAlive || SystemClock.elapsedRealtime() > end) throw IOException("the core did not take the VPN's device", e)
                Thread.sleep(10)
            } finally {
                socket.close()
            }
        }
    }

    private fun endCore() {
        val id = pid
        if (id == 0L) return
        android.os.Process.sendSignal(id.toInt(), 15)
        main.postDelayed({ if (pid == id) android.os.Process.sendSignal(id.toInt(), android.os.Process.SIGNAL_KILL) }, STOP_GRACE)
    }

    /** Ends the core, then the VPN and the service. */
    private fun shut() {
        if (!stopping) {
            stopping = true
            endCore()
        }
        // Else once the core has ended (ended), or has started (started).
        if (pid == 0L && !launching) finish()
    }

    private fun finish() {
        if (finished) return
        finished = true
        main.removeCallbacks(giveUp)
        main.removeCallbacks(forceOff)
        tun?.close()
        tun = null
        if (running === this) running = null
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
        onChange?.invoke()
    }

    override fun onDestroy() {
        stopping = true
        if (pid != 0L) android.os.Process.sendSignal(pid.toInt(), android.os.Process.SIGNAL_KILL)
        finish()
        if (instance === this) instance = null
        // Now a start reaches a new service.
        send(Msg.GONE)
        unbindApp()
        onChange?.invoke()
        super.onDestroy()
        if (again) startHeadless(applicationContext)
    }

    private fun icon(): Int {
        val id = resources.getIdentifier("ic_stat_bowel", "drawable", packageName)
        return if (id != 0) id else android.R.drawable.ic_lock_lock
    }

    private fun build(): Notification {
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL, "VPN", NotificationManager.IMPORTANCE_LOW))
        val open = packageManager.getLaunchIntentForPackage(packageName)
        val tap = open?.let { PendingIntent.getActivity(this, 0, it, PendingIntent.FLAG_IMMUTABLE) }
        val b = Notification.Builder(this, CHANNEL)
            .setSmallIcon(icon())
            .setContentTitle(title)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setShowWhen(false)
            .setContentIntent(tap)
        val s = status ?: return b.build()
        if (s.text.isNotEmpty()) b.setContentText(s.text)
        if (s.big.isNotEmpty()) b.setStyle(Notification.BigTextStyle().bigText(s.big))
        if (s.subText.isNotEmpty()) b.setSubText(s.subText)
        val ic = Icon.createWithResource(this, icon())
        val actions = mutableListOf<Notification.Action>()
        if (s.nextMode.isNotEmpty()) {
            val pick = PendingIntent.getService(
                this, 1,
                Intent(this, TunService::class.java).setAction(ACTION_MODE).putExtra(EXTRA_MODE, s.nextMode),
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            actions += Notification.Action.Builder(ic, s.nextLabel, pick).build()
        }
        if (s.stopLabel.isNotEmpty()) {
            val stop = PendingIntent.getService(
                this, 0, Intent(this, TunService::class.java).setAction(ACTION_STOP), PendingIntent.FLAG_IMMUTABLE,
            )
            actions += Notification.Action.Builder(ic, s.stopLabel, stop).build()
        }
        b.setActions(*actions.toTypedArray())
        return b.build()
    }

    /** Shows Go's latest status, when it reads differently and the screen is on. */
    private fun showStatus() {
        if (stopping || pid == 0L) return
        if (!getSystemService(PowerManager::class.java).isInteractive) return
        val s = status ?: return
        val key = "$s"
        if (key == shown) return
        shown = key
        getSystemService(NotificationManager::class.java).notify(NOTIFICATION_ID, build())
    }

    private fun foreground(title: String) {
        this.title = title
        shown = ""
        val n = build()
        try {
            if (Build.VERSION.SDK_INT >= 34) startForeground(NOTIFICATION_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
            else startForeground(NOTIFICATION_ID, n)
        } catch (e: IllegalStateException) {
            // From Android 12 a restart in the background may be refused the
            // foreground (unless battery optimization is off for the app). The
            // VPN runs on: Android's binding to an active VPN keeps the
            // process at a foreground service's priority.
            Log.w(TAG, "foreground refused", e)
            getSystemService(NotificationManager::class.java).notify(NOTIFICATION_ID, n)
        }
    }
}

/**
 * The autostart or background-management screens of the phones that stop
 * apps on their own, by manufacturer, most recent build first. Sub-brands
 * share their parent's screens: Redmi and POCO are MIUI or HyperOS, Honor's
 * older builds are EMUI, OnePlus and realme are ColorOS, iQOO is vivo.
 */
internal object AutostartScreens {
    private val xiaomi = listOf(
        "com.miui.securitycenter" to "com.miui.permcenter.autostart.AutoStartManagementActivity",
    )
    private val huawei = listOf(
        "com.huawei.systemmanager" to "com.huawei.systemmanager.startupmgr.ui.StartupNormalAppListActivity",
        "com.huawei.systemmanager" to "com.huawei.systemmanager.optimize.process.ProtectActivity",
    )
    private val oppo = listOf(
        "com.coloros.safecenter" to "com.coloros.safecenter.permission.startup.StartupAppListActivity",
        "com.coloros.safecenter" to "com.coloros.safecenter.startupapp.StartupAppListActivity",
        "com.oplus.safecenter" to "com.oplus.safecenter.permission.startup.StartupAppListActivity",
        "com.oppo.safe" to "com.oppo.safe.permission.startup.StartupAppListActivity",
    )
    private val vivo = listOf(
        "com.vivo.permissionmanager" to "com.vivo.permissionmanager.activity.BgStartUpManagerActivity",
        "com.iqoo.secure" to "com.iqoo.secure.ui.phoneoptimize.BgStartUpManager",
    )
    private val samsung = listOf(
        "com.samsung.android.lool" to "com.samsung.android.sm.ui.battery.BatteryActivity",
    )
    private val meizu = listOf(
        "com.meizu.safe" to "com.meizu.safe.permission.SmartBGActivity",
    )

    /** The screens to try, in order, for Build.MANUFACTURER; none for a phone that has none known. */
    fun forVendor(manufacturer: String): List<Pair<String, String>> = when (manufacturer.trim().lowercase()) {
        "xiaomi", "redmi", "poco" -> xiaomi
        "huawei", "honor" -> huawei
        "oppo", "oneplus", "realme" -> oppo
        "vivo", "iqoo" -> vivo
        "samsung" -> samsung
        "meizu" -> meizu
        else -> emptyList()
    }
}
