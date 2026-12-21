# mygo v1.0.0-beta.11 + Bowel 的补丁

原样拷自 `github.com/egoist/mygo@v1.0.0-beta.11`（391364077），只改下面列出的补丁（`go.mod` 仍 replace 到这里）。上游误提交的测试二进制 `ui.test`、`mygo.test`、`text.test` 没拷。

beta.11 已收进 #3240（32 位样式单元），所以删除 Bowel #523 带来的 `units32.go`、`units64.go` 和相关生成结果。beta.8 已收进 #3136、#3157、#3165，beta.9 已收进 #2982、#2983、#2984，beta.10 已收进 #3194（替代 Bowel 的 content.go Escape 补丁），beta.11 已收进 #2986、#2987、#2988、#2989、#2991、#2992。beta.11 仍未收进 #2980 和 #3008，#2985 的合并提交晚于 beta.11，因此这三组继续带着。

| 文件 | 状态 | 改了什么和原因 | 上游依据或处理 |
|---|---|---|---|
| ui/{theme,text,richtext,engine}.go | 仍需保留 | 桌面字号按窗口主题放大控件及富文本的显式字号，原有偏好只改默认字号 | Bowel #549 |
| internal/text/raster.go | 已删 | 保留最近 360 帧字形的图集逻辑 | #2982，beta.9 已收，删除补丁 |
| internal/text/paint_android.go | 仍需保留，已带过去 | Android 字重比要求重一级，最高到粗体。手机和电视上的 Roboto 小字避免发虚发灰 | Bowel 自己的取舍，不提上游 |
| internal/text/paint_android.go | 已删 | Android 整像素字形定位 | #2983，beta.9 已收，删除补丁 |
| internal/text/shadow.go | 已删 | 大文字阴影使用三遍盒式模糊 | #2984，beta.9 已收，删除补丁 |
| internal/mobile/android/app/src/main/res/values-v31/themes.xml | 已删 | Android 12 启动画面隐藏 app 图标 | #2988，beta.11 已收，`mygo.json` 使用 `android.hideSplashIcon: true` |
| internal/gpu/damage.go, internal/gpu/gl/{egl_android,gl}.go (+damage_test.go, history_test.go), ui/gpu_android.go | Bowel 重写 | 按 buffer age 累计最近几帧的改动（`gpu.History`）再局部重画，双缓冲、三缓冲都能用，并把改动范围交给 `EGL_KHR_partial_update` 和 `swap_buffers_with_damage`。不再用 EGL_BUFFER_PRESERVED。默认只在 PowerVR（电视）和 Adreno 8 系（PLU110 的 Adreno 825 实测无闪回，首页省约 17% CPU、活动页省约 25%）上打开，其余 Adreno/Mali 有过闪回旧页，没实测前仍整帧重画；`MYGO_PARTIAL=1/0` 强制开关 | 取代 #3008 的做法 |
| internal/gpu/gl/{gl.go,load_*.go,shader.glsl} | Bowel 新增 | Android 不用双源混合（它没有子像素文字）；不透明填充的内部用极简着色器且不混合；图层内部用只取样乘透明度的着色器；带缩放、平移的批次也有各自的小着色器。电视上整帧从约 55 ms 降到约 10 ms | beta.11 和上游都未包含，待提上游 |
| internal/gpu/gl/programs_{android,other}.go, egl_android.go | Bowel 新增 | 着色器在低优先级线程里编译，编好的存进 app 缓存，下次直接读。电视驱动编译一个要 300 ms | 同上 |
| internal/gpu/gl/{gl,programs_android,programs_other}.go, shader.glsl | Bowel 新增 | 大块纯色填充（半透明罩层、带边框的卡片）的内部用只写颜色的程序画，四边才用完整的程序（`fillCore`、`drawInside`）；一批里有几块大的就逐块处理。只在 PowerVR 上打开（`insidesApart`，`MYGO_INSIDES=1/0` 强制开关）：Adreno 825 上没有收益，多出的绘制反而更慢。Android 上缩放或旋转的边缘按距离算抗锯齿，不再逐点采样 16 次（`fastEdges`，只在 Android 打开）。电视上首页整屏重画 33.6 → 15.2 ms，展开中途 46 → 24 ms | 同上 |
| internal/gpu/gl/profile.go, ui/gpu_android.go | Bowel 新增 | 环境变量 `MYGO_GPU_PROFILE` 指向的文件出现时，把下一帧每个批次的 GPU 耗时写进日志，并核对分开画内部后的像素 | 只用于分析 |
| internal/text/{keptglyphs,paint_android,hostfonts}.go (+keptglyphs_test.go) | Bowel 新增 | 系统画好的字形和词宽存进 app 缓存，下次启动直接读，最多 4 MB；含数字的词不存。按系统字体文件和两个试画的字判断字体有没有变，变了就重画。电视冷启动首帧 197 → 100 ms | 同上 |
| internal/gpu/{cull,gpu,replay}.go (+cutout_test.go) | Bowel 新增 | 半透明填充被后面的不透明卡片挡住的部分不画（`cutOut`），首页格子后的整屏底色只剩缝隙 | 同上 |
| ui/{paint,group}.go | Bowel 新增 | 恢复 `scene.FoldTranslations` 的调用：beta 版重写 ui 后没有代码再调它，平移中的内容全走通用着色器。透明度高于 511/512 按不透明画，不建图层 | 上游回退，待提上游 |
| ui/{rasterscale,morph}.go, ui/rasterscale_android.go, internal/mobile/android/mygo/src/main/java/dev/mygo/Text.kt | Bowel 新增 | Android 上缩放中的文字每个倍频只栅格化两档字号；画字形时位图只清、只拷字形大小那一块，像素缓冲复用。展开卡片时一个字形从约 1 ms 降到约 0.55 ms，个数也少约四成 | 同上 |
| ui/{spatial_region,spatial_plate}.go (+spatial_region_test.go), ui/{spatial,input,paint,focusring,tooltip,touch,node,theme,sidebar,engine}.go, docs/ui/input.md | Bowel 新增 | 遥控器分层导航：`FocusRegion`/`FocusHome`/`FocusStart`/`EnterFocusRegion`，长按 OK 拿起并移动 `OnFocusMove`，反色焦点 `Theme.Spatial`（焦点所在区域的底色可带圆角和内缩：`LiftRadius`、`LiftInset`）、`FocusAsIs`。区域里方向键经过单选项不改选择；没有可停留的内容时方向键直接滚动；返回还有一层可退时告诉 Android 不要离开应用 | 未提上游 |
| ui/path.go (+path_trim_test.go) | Bowel 新增 | `Path.Trim` 不再因浮点取整把一条线断成许多段，边缘不再变粗 | 待提上游 |
| ui/virtual.go, ui/engine.go, ui/input.go (+list_handback_test.go) | Bowel 新增 | 列表里内容变了的行重建时，把焦点交还给新行里同一位置的元素，按键先于下一帧到达也算数 | 未提上游 |
| internal/mobile/android/mygo/src/main/java/dev/mygo/SurfaceWindow.kt | 已删 | 电视遥控器 OK 键和首次方向键处理 | #2989，beta.11 已收，删除补丁 |
| cmd/mygo/config.go, cmd/mygo/android.go (+android_tv_test.go), packages/cli/index.d.ts, docs/configuration.md | 仍需保留，已带过去 | `android.tvBanner` 让 Android TV 启动器显示 Bowel | #2985 的合并提交 `21e88ebd4` 晚于 beta.11，已手动带入 |
| cmd/mygo/config.go, cmd/mygo/android.go (+android_launcher_test.go), packages/cli/index.d.ts, docs/configuration.md | 已删 | `android.launcherAlias` 和带路径的 app link | #2986、#2987，beta.11 已收，删除补丁 |
| ui/spatial.go (+spatial_test.go), ui/engine.go, ui/input.go, ui/textinput.go, internal/uimigrate/uiapi.go, docs/ui/input.md | 仍需保留，已带过去 | `Context.SetSpatialFocus(true)` 的电视空间焦点，以及平局和相接边缘的修复 | #2980 仍开放，保留并重新生成 `uiapi.go` |
| cmd/mygo/config.go, ios.go, mobile_dev.go (+mobile_config_test.go), packages/cli/index.d.ts, docs/configuration.md, docs/mobile/building.md（及 docs-zh） | 已删 | `ios.identifier` | #2991，beta.11 已收，删除补丁 |
| cmd/mygo/config.go, ios.go (+ios_sign_test.go), packages/cli/index.d.ts, docs/configuration.md, docs/mobile/building.md（及 docs-zh） | 已删 | `ios.distribution: unsigned` | #2992，beta.11 已收，删除补丁 |
| internal/styleattr/{attr,units,units32,units64}.go, ui/{style,styleunits}.go (+styleunits_test.go, styletable_test.go) | 已删 | 32 位样式单元生成 | #3240，beta.11 已收，删除补丁 |
| ui/transition.go (+match_test.go) | 已删 | `carryFlights` 避免祖先重新布局时飞行元素跳动 | #3136，beta.8 已收，删除补丁 |
| cmd/mygo/installscript.go (+installscript_test.go) | 已删 | Linux 安装脚本检查 GTK 4.14 | #3157，beta.8 已收，删除补丁 |
| ui/touch.go, ui/inputmore.go (+back_dialog_test.go) | 已删 | Android 返回键先关闭 Sheet 或 Drawer | #3165，beta.8 已收，删除补丁 |
| ui/framerate.go, ui/window.go (+repaint_test.go) | 仍需保留，已带过去 | 缓存刷新率并避免后台更新把已处于 60Hz 以上的节流立刻切回 0 | beta.11 未包含 Bowel 的性能取舍，保留 |
| internal/darwin/surface.go | 仍需保留，已带过去 | `SetFrameRate` 记录节流频率，低帧率窗口使用正确的 CADisplayLink 暂停判断 | beta.11 未包含，保留 |
| ui/path.go (+path_crowd_test.go) | Bowel 新增 | 图集还没长到 4096² 时，文字没位置就先扩图，不再把大路径提前交给 CPU（之后约 120 帧都走 CPU）。Linux 自带字体在 2 倍缩放下展开首页格子会触发 | beta.11 和上游 main 都未包含，待提上游 |
| internal/reactive/{scope,reactive,owner}.go, ui/engine.go (+ui/current_window_test.go) | Bowel 新增 | 绑定、memo、Watch、Effect 记住自己在哪个窗口里建的，重算时 `ui.Current` 就是那个窗口。原来在触发它的窗口里重算：托盘面板的处理函数没返回时主窗口变尺寸，主窗口会按面板的 320 宽排成手机布局，之后只跟着面板走 | beta.12 和上游 main（334756b54）都未包含，待提上游 |
| internal/scene/atlas.go, ui/path.go (+atlas_test.go) | 仍需保留，已带过去 | 细长竖条复用图集 shelf，并在合适时直接切片，减少 path spill | beta.11 未包含，保留 |
| internal/scene/atlas.go (+atlas_test.go) | Bowel 新增 | 图集一帧改了 32 处以上时，原来把所有改动的外接矩形整块重传：进一个新页面时字形和图标落在好几层 shelf 上，外接矩形接近整张图集，一帧要传几 MB。现在只把挨着的改动合并（合并一次多带的没改像素不超过 65536 个）；合并后仍多于 32 块，或者分开传平均每多一次上传省不到 256 KB（模拟器上一次上传约 1 ms，和传 64–250 KB 相当），就照旧传整块，所以不会比原来慢 | beta.12 和上游 main（f4b5a13b）都未包含，待提上游 |
| internal/windows/surface.go, internal/windows/window.go, internal/scene/atlas.go, internal/text/raster.go, ui/path_spill.go, ui/window.go (+occluded_test.go) | 仍需保留，已带过去 | 托盘隐藏窗口触发遮挡事件，隐藏 5 秒后释放 GPU、软件缓冲、spill 和空闲图集 | Bowel #490 的修复，beta.11 未包含，保留 |
| ui/window.go, ui/engine.go (+occluded_test.go, closed_window_test.go) | Bowel 新增 | 窗口要的帧 5 秒没来（切到别的工作区、被挡住或最小化），就只排版、不绘制地走一遍，结束离场动画并释放已经移除的元素；以前这些元素只在画帧时释放，窗口看不见多久就攒多久，Linux 上最后让 GC 占满 CPU | Bowel #566，beta.11 和上游 main 都未包含，待提上游 |
| ui/touch.go (+touch_fling_test.go) | Bowel 新增 | 系统关了动画（安卓开发者选项里动画程序时长缩放为关，iOS 减弱动态效果）时，手指松手照样惯性滑动，原来列表只跟着手指走、一松手就停 | Bowel #548，从上游 #3483（修 #3478）原样带入，beta.12 已收，升到 beta.12 时删除 |
| ui/touch.go, ui/virtual.go (+touch_refresh_test.go) | Bowel 新增 | 手指拖动或滚轮滑动虚拟列表时数据刚好刷新，行高重新估算带来的位置变化不再算成滚动距离，避免列表在中段被拉伸、松手后弹回而不是惯性滑动，也避免滚一格跳过几十行 | Bowel #548，beta.11 未包含，待提上游 |
| ui/touch.go, ui/dragdrop.go, ui/engine.go (+touch_drag_test.go) | Bowel 新增 | 手指拖动 `Drag` 的值时总能收尾。原来移动 4 DIP 就开始拖，到 8 DIP 才决定是不是滚动，决定滚动后拖动没人结束，抬手后还挂着，下一次点别处就把值放了过去。现在跟手的把手（`DragAxis`）一直拖到抬手，iOS 从边缘右滑返回和滚动接管时结束拖动 | Bowel #578，beta.11 未包含，待提上游 |
| internal/gpu/{cull,gpu,replay}.go, docs/architecture.md (+gpu_test.go, replay_test.go, gputest/cull.go) | Bowel 新增 | 直角、边在整像素上的矩形不再按抗锯齿边留余量，同样大小的整页底色能互相盖住；大块纯色底只画露出来的部分。手机页面都叠在状态栏下面，原来一层也剔不掉，每帧给整屏涂 4.7 遍 | Bowel #548，beta.12 和上游 main 都未包含，待提上游 |
| internal/gpu/gl/{gl,load_android,load_linux,load_js}.go, internal/gpu/gl/shader.glsl, docs/architecture.md (+classes_test.go) | Bowel 新增 | 安卓的 GL 绘制按批次类别用各自的小着色器，和 Metal、D3D11、Vulkan 一样。通用着色器在 Mali-G51、G52、G57 上寄存器不够，每个像素都往内存溢出。每帧最多编译一个，没编好前用通用的。浏览器仍用通用的 | Bowel #548，beta.12 和上游 main 都未包含，待提上游 |
| internal/mobile/android/mygo/src/main/java/dev/mygo/HostImpl.kt, internal/mobile/android/mygo/build.gradle.kts (+src/test/java/dev/mygo/PickTypesTest.kt) | Bowel 新增 | 安卓选文件只在扩展名都是图片、声音、视频时按类型过滤，别的一律显示所有文件。原来按扩展名查出的类型过滤，「下载」把 .yaml 报成 application/octet-stream、或 conf 这类扩展名没有类型时，要选的文件是灰的（TG 群 OPPO Reno3 报） | beta.11 和上游 main 都未包含，待提上游 |
| internal/mobile/android/mygo/src/main/java/dev/mygo/HostImpl.kt, internal/mobile/ios/Sources/MyGoHost/Host.swift | Bowel 新增 | `Dialog.SaveCopy`：安卓系统没有保存文件的选择器时（部分电视）返回错误，原来一直等不到结果；iOS 选择器关闭后删掉交给它的那份临时文件，原来一直留在临时目录 | Bowel #665，beta.11 未包含，待提上游 |
| internal/mobile/android/mygo/src/main/java/dev/mygo/HostImpl.kt（`saveType`，测试在 SaveTypeTest.kt） | Bowel 新增 | `Dialog.SaveCopy`：系统不认识的后缀（如 .bowel、.log）改用 `application/x-<后缀>` 类型，原来一律是 `application/octet-stream`，ColorOS 的选择器会把后缀换成 .bin | Bowel #665，beta.11 未包含，待提上游 |
| ui/{animated,animatedcolor,engine,frameclock,match,motion,router,router_swipe,transition}.go (+presented_test.go, motion_more_test.go, router_transition_test.go, router_swipe_test.go) | Bowel 新增 | 上一帧显示时没在动的东西开始动画，如果这一帧从开始到显示用了两个刷新间隔以上，这段动画顺延到这一帧显示前一个刷新间隔处接着走。原来动画从点击那一刻按时钟计时，新页面第一帧慢多少，滑入就少掉开头多少，看起来是跳出来的。同一个元素这一帧里开始的几项（位置、大小、淡入）顺延同样多，保持同步。上一帧显示时已经在动的那一项（半路转向、关键帧接手、飞行中途折返、内容或阴影没变完又变）之后不管被送去哪都照旧按时钟走，所以每一帧都慢时动画不会被拖慢；被 Stop、Jump、减弱动态效果下直接到位或换页重新摆位停下的算静止。路由切换的页面、底板和暗层不归这里管，只按 `routeView.late` 等一次，免得同一帧顺延两次；放弃滑动返回时页面滑回去归这里管，收尾计时跟着顺延；Timeline、OnFrame 和滚动惯性不在内 | beta.12 和上游 main（f4b5a13b）都未包含，待提上游 |
| ui/{match,transition,tester_match}.go, docs/ui/{motion,transitions}.md (+match_test.go) | Bowel 新增 | 共享元素（`Match`）带文字时，`ScaleContent` 以第一段文字的起点、基线和字号为准等比缩放，外框比例不同也不拉伸文字；`Fly` 的元素来自不飞的那个时，后者不再同时显示；不飞的元素所在的容器自己在移动时，仍从原来的位置出发。`Tester.Flights` 供测试逐帧检查 | 待提上游 |
| content.go (+content_test.go) | 已删 | 只给浮动窗口和面板注册窗口级 Escape，普通窗口让 Android 继续处理 Back | #3194（beta.10）改成 `Conn.Escape` 返回是否关了窗口，没关的 Escape 在触屏上继续变成 Back，删除补丁 |
| internal/gpu/metal/metal.go, docs/architecture.md (+metal_test.go) | Bowel 新增 | iPhone 的 GPU 不属于 Mac2 而属于 Apple 系列，原来被当成老显卡，每个批次都用通用着色器，不透明底色也逐层混合；页面推入时 iPhone 14 Pro 只有 32～39 帧。现在也认 Apple4 及以上 | beta.11 未包含，待提上游 |
| ui/{router,motion}.go (+router_transition_test.go) | Bowel 新增 | 页面推入时某一帧来晚了，动画从上次的位置接着走，不再跳过中间一段 | beta.11 未包含，待提上游 |
| ui/engine.go (+router_transition_test.go) | Bowel 新增 | 补回 `scene.FoldTranslations()`。0.x 的 ui 有 6 处调用，1.0 重写后一处不剩，只平移的内容因此全走通用着色器，底色也不再遮住下面的内容。页面推入时 iPhone 14 Pro 每帧 GPU 要 35～70 ms | beta.11 和上游 main 都漏了，待提上游 |
| internal/mobile/{refresh,surface,backend,glue_ios}.go, ios/MyGo.h, ios/Sources/MyGoHost/SurfaceWindow.swift (+refresh_test.go) | Bowel 新增 | iOS 连续出帧时显示时钟不再每帧停一次，刷新时直接问 Go 要不要画；120 Hz 屏幕最低要 80 Hz，原来允许降到 30 Hz | beta.11 未包含，待提上游 |
| ui/{router,router_slide,router_swipe,touch}.go (+router_transition_test.go, touch_test.go) | Bowel 新增 | 页面切换的层级：前面一页站在一张通到屏幕上下边缘的底板上（带阴影和一条细边），下面一页压暗并少移动；0.x 有压暗，1.0 丢了，而且只在安全区里滑。iOS 可以从页面任意位置右滑返回，松手后按手指的速度接着走，曲线也换成接近 UIKit 的 | beta.11 未包含，待提上游 |
| ui/{touch,touch_cupertino,touch_spline}.go (+touch_cupertino_test.go, touch_cancel_test.go, testdata/uiscrollview) | Bowel 新增 | iOS 滚动按 UIScrollView 的实测来：起步距离、抛出速度、连续轻扫加速、停止和回弹，测试逐帧对照系统录制。另修一处 Bowel 发现的问题：手指落下不再算鼠标悬停，以前碰到的行会立刻变亮并一直亮到滚动结束 | beta.11 未包含，待提上游 |
| ui/{hooks,node,touch}.go, docs/ui/input.md (+touch_pan_test.go) | Bowel 新增 | `Element.OnPan`：手指或惯性滑动滚动容器之前，外层先拿走一部分距离，剩下的再给容器。路由组的标题靠它先收起，收完列表接着手指走 | beta.12 未包含，待提上游 |
| ui/tooltip.go (+dragdrop_test.go) | Bowel 新增 | 正在拖 `Drag` 的值时不显示提示。原来拖着一行经过别的行的手柄，那一行的提示会弹出来，盖住要放的位置 | beta.11 未包含，待提上游 |
| internal/mobile/android/mygo/src/main/java/dev/mygo/SurfaceWindow.kt | Bowel 新增 | 安卓窗口同时指名当前分辨率下最快的显示模式。ColorOS、OxygenOS 不理会 surface 的刷新率请求，不认识的应用一直停在 60 Hz（OPPO Pad Mini 实测）。电视除外，切模式可能黑屏 | beta.11 未包含，待提上游 |
| internal/raster/clipmask.go、raster.go | Bowel 新增 | 只沿坐标轴缩放和平移的圆角裁剪，遮罩内部整段填充，只有边缘逐像素计算，像素与原来一致。安卓滚到头的拉伸回弹每帧都让每张圆角卡片重算遮罩，OPPO Pad Mini 上设置的皮肤一屏由 52 帧升到 110 帧左右 |
| ui/window.go (+occluded_test.go) | Bowel 新增 | 最后一个窗口关掉时也释放共用的字形图集，原来只有窗口藏着满 5 秒才释放。轻量模式关窗口后，托盘里的 app 不再留着界面的字形 | Bowel #655，待提上游 |
| internal/linux/{waylandfallback,app}.go, docs/architecture.md (+waylandfallback_test.go) | Bowel 新增 | GTK 4.15～4.18 按合成器给的最高版本绑定 `zwp_linux_dmabuf_v1`，第 6 版起没有 `main_device` 事件，GTK 在 `gtk_init_check` 里读空指针崩溃；KWin 从 Plasma 6.8 起提供第 6 版。GTK 启动前先问合成器的版本，会崩时让 GDK 只用 X11（`gdk_set_allowed_backends`，不改环境变量） | Bowel #658，beta.14 未包含，待提上游 |
| cmd/mygo/{config,bundle,nsis,dev}.go, deeplink.go, internal/{platform,darwin,linux,windows,fake,web,unsupported} 的 deeplink 部分, packages/cli/index.d.ts, docs/{app,configuration}.md（及 docs-zh）(+cli_test.go, deeplink_test.go, internal/linux/deeplink_scheme_test.go) | Bowel 新增 | `optionalUrlSchemes`：别的应用也有的协议（`clash`），安装时不注册，macOS 上以 `LSHandlerRank` `Alternate` 声明，排在别的应用后面，运行时 `RegisterURLScheme` 才成为默认。`URLSchemeHandler`/`SetURLSchemeHandler` 查出并还给原来的应用；macOS 的 `UnregisterURLScheme` 改为交给另一个声明了该协议的应用，没有时返回 `ErrUnsupported` | 未提上游 |

## 还没搬过来的补丁

下面几组改的是 0.11.1 的立即模式 `ui`，1.0 引擎换了实现，当前版本没有直接可带的补丁，建议分别提上游并在新引擎上重写：

- 电视遥控空间焦点里 #2980 之外的 `Element.FocusEntry`、`Tester.FocusedRect`（墨色胶囊焦点已由 `Theme.Spatial` 取代）
- Android fling 样条、松手速度、EdgeEffect 回弹
- Android/iOS 页面推入和预测返回动画
- Sheet/Drawer 起步、M3 动画、`DraggableOptions.Band`
- Mali 上按批次类别使用精简程序、不透明批次关闭混合
- 手机缩放 1～1.09 不重光栅
