package dev.mygo

import org.junit.Assert.assertEquals
import org.junit.Test

class SaveTypeTest {
    private val types = mapOf("png" to "image/png", "bin" to "application/octet-stream", "raw" to "application/octet-stream")

    private fun of(name: String) = saveType(name) { types[it] }

    @Test
    fun knownTypesStay() {
        assertEquals("image/png", of("code.PNG"))
    }

    @Test
    fun unknownExtensionsKeepTheirName() {
        assertEquals("application/x-bowel", of("bowel-2026-12-18.bowel"))
        assertEquals("application/x-log", of("bowel-log.log"))
        assertEquals("application/x-raw", of("a.raw"))
    }

    @Test
    fun noUsableExtension() {
        assertEquals("application/octet-stream", of("README"))
        assertEquals("application/octet-stream", of("a."))
        assertEquals("application/octet-stream", of("a.配置"))
    }
}
