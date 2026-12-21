package dev.bridge.app

import dev.bridge.app.crypto.BridgeIdentity
import dev.bridge.app.crypto.VerifiedPeerCert
import dev.bridge.app.transfer.ProtocolValidation
import okhttp3.OkHttpClient
import okhttp3.Request
import org.bouncycastle.asn1.x500.X500Name
import org.bouncycastle.asn1.x509.Extension
import org.bouncycastle.asn1.x509.GeneralName
import org.bouncycastle.asn1.x509.GeneralNames
import org.bouncycastle.cert.jcajce.JcaX509CertificateConverter
import org.bouncycastle.cert.jcajce.JcaX509v3CertificateBuilder
import org.bouncycastle.operator.jcajce.JcaContentSignerBuilder
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.math.BigInteger
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.SecureRandom
import java.security.cert.X509Certificate
import java.security.spec.ECGenParameterSpec
import java.util.Base64
import java.util.Date
import java.util.concurrent.atomic.AtomicReference
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLServerSocket
import javax.net.ssl.X509TrustManager

class ProtocolAndCryptoTest {

    @Test
    fun deriveSasMatchesGoGoldenVectorAndIsSymmetric() {
        val sasAB = BridgeIdentity.deriveSAS("aaaa", "bbbb", "nonce1", "nonce2")
        val sasBA = BridgeIdentity.deriveSAS("bbbb", "aaaa", "nonce2", "nonce1")
        assertEquals("775238", sasAB)
        assertEquals(sasAB, sasBA)
    }

    @Test
    fun extractPeerIdentityAcceptsValidBoundCertAndRejectsWrongSan() {
        val kpGen = KeyPairGenerator.getInstance("EC").apply {
            initialize(ECGenParameterSpec("secp256r1"), SecureRandom())
        }
        val kp = kpGen.generateKeyPair()
        val deviceId = BridgeIdentity.sha256Hex(kp.public.encoded)

        val validCert = buildSelfSignedCert(kp.public, kp.private, "bridge://$deviceId")
        val rawSans = BridgeIdentity.extractSanUrisFromRawExtension(validCert)
        assertTrue("expected raw ASN.1 SAN to contain bridge://$deviceId, got $rawSans", rawSans.contains("bridge://$deviceId"))
        val verified = BridgeIdentity.extractPeerIdentity(validCert)
        assertNotNull("extractPeerIdentity returned null for valid cert (deviceId=$deviceId, rawSans=$rawSans)", verified)
        assertEquals(deviceId, verified?.deviceId)
        assertEquals(BridgeIdentity.sha256Hex(validCert.encoded), verified?.certSha256)

        val wrongSanCert = buildSelfSignedCert(kp.public, kp.private, "bridge://0000000000000000")
        assertNull(BridgeIdentity.extractPeerIdentity(wrongSanCert))

        val otherKp = kpGen.generateKeyPair()
        val wrongSigCert = buildSelfSignedCert(kp.public, otherKp.private, "bridge://$deviceId")
        assertNull(BridgeIdentity.extractPeerIdentity(wrongSigCert))
    }

    @Test
    fun validateTransferIdMatchesGoRules() {
        assertTrue(ProtocolValidation.isValidTransferId("12345678"))
        assertTrue(ProtocolValidation.isValidTransferId("550e8400-e29b-41d4-a716-446655440000"))
        assertTrue(ProtocolValidation.isValidTransferId("transfer_ABC-123456"))
        assertTrue(ProtocolValidation.isValidTransferId("a".repeat(64)))

        val invalid = listOf(
            "",
            "short",
            "..",
            "../escape123",
            "../../etc/passwd",
            "abc/def12345",
            "abc\\def12345",
            "abc def 12345",
            "abc\u0000def12345",
            "abc..def12345",
            "a".repeat(65),
        )
        for (id in invalid) {
            assertFalse("expected '$id' to be rejected", ProtocolValidation.isValidTransferId(id))
        }
    }

    @Test
    fun sanitizeRelativePathRejectsTraversalAndReservedNames() {
        assertEquals("photos/2026/holiday.jpg", ProtocolValidation.sanitizeRelativePath("photos/2026/holiday.jpg"))
        assertEquals("docs/readme.md", ProtocolValidation.sanitizeRelativePath("docs\\readme.md"))
        assertEquals("a/b.txt", ProtocolValidation.sanitizeRelativePath("./a/./b.txt"))

        val invalid = listOf(
            "",
            ".",
            "./",
            "/etc/passwd",
            "\\Windows\\System32\\cmd.exe",
            "C:\\Users\\test\\evil.exe",
            "../secret.txt",
            "foo/../../bar.txt",
            "folder/CON.txt",
            "NUL",
            "null\u0000byte.txt",
            "bad\nname.txt",
        )
        for (path in invalid) {
            assertNull("expected '$path' to be rejected", ProtocolValidation.sanitizeRelativePath(path))
        }
    }

    @Test
    fun parseQrUriValidatesSchemeFieldsAndExpiry() {
        val validUri = "bridge://pair?v=1&id=abc123&name=MacBook+Pro&os=darwin&pk=PUBKEY&cert=CERTPIN&ep=192.168.1.10%3A53317,100.64.0.1%3A53317&nonce=deadbeef&exp=2000"
        val parsed = ProtocolValidation.parseQrUri(validUri, nowEpochSec = 1000L)
        assertEquals("abc123", parsed.deviceId)
        assertEquals("MacBook Pro", parsed.name)
        assertEquals("darwin", parsed.os)
        assertEquals("PUBKEY", parsed.publicKeyB64)
        assertEquals("CERTPIN", parsed.certSha256)
        assertEquals(listOf("192.168.1.10:53317", "100.64.0.1:53317"), parsed.endpoints)
        assertEquals("deadbeef", parsed.nonce)

        assertThrowsIllegalState { ProtocolValidation.parseQrUri(validUri, nowEpochSec = 3000L) }
        assertThrowsIllegalArg { ProtocolValidation.parseQrUri("https://example.com/pair?id=a", nowEpochSec = 1000L) }
        assertThrowsIllegalArg { ProtocolValidation.parseQrUri("bridge://pair?v=1&id=onlyid", nowEpochSec = 1000L) }
    }

    @Test
    fun semverUpdateComparisonAndReleaseUrlValidation() {
        assertTrue(ProtocolValidation.isNewerVersion("0.2.2", "v0.2.3"))
        assertTrue(ProtocolValidation.isNewerVersion("0.2.2", "v0.3.0"))
        assertTrue(ProtocolValidation.isNewerVersion("0.2.2", "v1.0.0"))
        assertTrue(ProtocolValidation.isNewerVersion("0.2.2", "v0.2.3-rc1"))
        assertFalse(ProtocolValidation.isNewerVersion("0.2.2", "v0.2.2"))
        assertFalse(ProtocolValidation.isNewerVersion("0.2.2", "v0.2.1"))
        assertFalse(ProtocolValidation.isNewerVersion("0.2.2", "invalid"))

        assertEquals(
            "https://github.com/Mohi1038/bridge/releases/tag/v0.3.0",
            ProtocolValidation.safeReleaseUrl("https://github.com/Mohi1038/bridge/releases/tag/v0.3.0"),
        )
        assertEquals(
            "https://github.com/Mohi1038/bridge/releases/latest",
            ProtocolValidation.safeReleaseUrl("https://evil.example/apk"),
        )
    }

    @Test
    fun okHttpHandshakeCapturesVerifiedSelfSignedPeerCert() {
        val kpGen = KeyPairGenerator.getInstance("EC").apply {
            initialize(ECGenParameterSpec("secp256r1"), SecureRandom())
        }
        val serverKp = kpGen.generateKeyPair()
        val serverDeviceId = BridgeIdentity.sha256Hex(serverKp.public.encoded)
        val serverPubB64 = Base64.getEncoder().encodeToString(serverKp.public.encoded)
        val serverCert = buildSelfSignedCert(serverKp.public, serverKp.private, "bridge://$serverDeviceId")
        val serverCertSha = BridgeIdentity.sha256Hex(serverCert.encoded)

        val ks = KeyStore.getInstance(KeyStore.getDefaultType()).apply {
            load(null, null)
            setKeyEntry("server", serverKp.private, CharArray(0), arrayOf(serverCert))
        }
        val kmf = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm()).apply {
            init(ks, CharArray(0))
        }
        val serverCtx = SSLContext.getInstance("TLSv1.3").apply {
            init(kmf.keyManagers, null, SecureRandom())
        }
        val serverSocket = (serverCtx.serverSocketFactory.createServerSocket(0) as SSLServerSocket).apply {
            enabledProtocols = arrayOf("TLSv1.3")
        }
        val port = serverSocket.localPort
        val serverThread = Thread {
            serverSocket.use { srv ->
                srv.accept().use { sock ->
                    val buf = ByteArray(1024)
                    sock.getInputStream().read(buf)
                    val body = "{\"ok\":true}".toByteArray(Charsets.UTF_8)
                    val resp = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: ${body.size}\r\nConnection: close\r\n\r\n"
                    sock.getOutputStream().write(resp.toByteArray(Charsets.UTF_8))
                    sock.getOutputStream().write(body)
                    sock.getOutputStream().flush()
                }
            }
        }
        serverThread.start()

        val capturedPeer = AtomicReference<VerifiedPeerCert?>(null)
        val tm = object : X509TrustManager {
            override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {}
            override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
                val leaf = chain?.firstOrNull() ?: throw java.security.cert.CertificateException("missing")
                val verified = BridgeIdentity.extractPeerIdentity(leaf)
                    ?: throw java.security.cert.CertificateException("bad san")
                assertEquals(serverDeviceId, verified.deviceId)
                assertEquals(serverCertSha, verified.certSha256)
                capturedPeer.set(verified)
            }
            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
        }
        val clientCtx = SSLContext.getInstance("TLSv1.3").apply {
            init(null, arrayOf(tm), SecureRandom())
        }
        val client = OkHttpClient.Builder()
            .sslSocketFactory(clientCtx.socketFactory, tm)
            .hostnameVerifier { _, _ -> true }
            .build()

        val req = Request.Builder().url("https://127.0.0.1:$port/v1/pair/request").build()
        client.newCall(req).execute().use { resp ->
            assertEquals(200, resp.code)
        }
        serverThread.join(3000)

        val peer = capturedPeer.get()
        assertNotNull("Expected TrustManager callback to capture self-signed peer identity", peer)
        assertEquals(serverDeviceId, peer?.deviceId)
        assertEquals(serverCertSha, peer?.certSha256)
        assertEquals(serverPubB64, peer?.publicKeyB64)
    }

    private fun buildSelfSignedCert(
        pub: java.security.PublicKey,
        signerPriv: java.security.PrivateKey,
        sanUri: String,
    ): X509Certificate {
        val now = Date(System.currentTimeMillis() - 60_000L)
        val exp = Date(now.time + 3600_000L)
        val subject = X500Name("CN=Bridge Test")
        val builder = JcaX509v3CertificateBuilder(subject, BigInteger(64, SecureRandom()), now, exp, subject, pub)
        val san = GeneralNames(GeneralName(GeneralName.uniformResourceIdentifier, sanUri))
        builder.addExtension(Extension.subjectAlternativeName, false, san)
        val signer = JcaContentSignerBuilder("SHA256withECDSA").build(signerPriv)
        return JcaX509CertificateConverter().getCertificate(builder.build(signer))
    }

    private fun assertThrowsIllegalState(block: () -> Unit) {
        try {
            block()
            throw AssertionError("Expected IllegalStateException")
        } catch (_: IllegalStateException) {
            // expected
        }
    }

    private fun assertThrowsIllegalArg(block: () -> Unit) {
        try {
            block()
            throw AssertionError("Expected IllegalArgumentException")
        } catch (_: IllegalArgumentException) {
            // expected
        }
    }
}
