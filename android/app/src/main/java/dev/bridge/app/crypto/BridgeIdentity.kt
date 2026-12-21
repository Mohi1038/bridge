package dev.bridge.app.crypto

import android.content.Context
import org.bouncycastle.asn1.ASN1OctetString
import org.bouncycastle.asn1.x500.X500Name
import org.bouncycastle.asn1.x509.Extension
import org.bouncycastle.asn1.x509.GeneralName
import org.bouncycastle.asn1.x509.GeneralNames
import org.bouncycastle.cert.jcajce.JcaX509CertificateConverter
import org.bouncycastle.cert.jcajce.JcaX509v3CertificateBuilder
import org.bouncycastle.jce.provider.BouncyCastleProvider
import org.bouncycastle.operator.jcajce.JcaContentSignerBuilder
import java.io.File
import java.math.BigInteger
import java.security.KeyFactory
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.MessageDigest
import java.security.PrivateKey
import java.security.SecureRandom
import java.security.Security
import java.security.cert.CertificateFactory
import java.security.cert.X509Certificate
import java.security.spec.ECGenParameterSpec
import java.security.spec.PKCS8EncodedKeySpec
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import java.util.Date
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLServerSocketFactory
import javax.net.ssl.X509TrustManager

data class VerifiedPeerCert(
    val deviceId: String,
    val certSha256: String,
    val publicKeyB64: String,
)

/**
 * Manages the Android device's ECDSA P-256 long-term identity, bound X.509 certificate
 * with `bridge://<deviceId>` SAN, TLS 1.3 mTLS socket factories, and HKDF-SHA256 SAS code.
 */
class BridgeIdentity private constructor(
    val deviceId: String,
    val publicKeyB64: String,
    val certSha256: String,
    val keyPair: KeyPair,
    val certificate: X509Certificate,
) {
    companion object {
        init {
            if (Security.getProvider(BouncyCastleProvider.PROVIDER_NAME) == null) {
                Security.addProvider(BouncyCastleProvider())
            }
        }

        fun loadOrCreate(context: Context): BridgeIdentity {
            val dir = File(context.filesDir, "bridge_identity").apply { mkdirs() }
            val privFile = File(dir, "p256.pkcs8")
            val pubFile = File(dir, "p256.spki")
            val certFile = File(dir, "cert.der")

            val kp = if (privFile.exists() && pubFile.exists()) {
                val kf = KeyFactory.getInstance("EC")
                val priv: PrivateKey = kf.generatePrivate(PKCS8EncodedKeySpec(privFile.readBytes()))
                val pub = kf.generatePublic(X509EncodedKeySpec(pubFile.readBytes()))
                KeyPair(pub, priv)
            } else {
                val gen = KeyPairGenerator.getInstance("EC")
                gen.initialize(ECGenParameterSpec("secp256r1"), SecureRandom())
                val pair = gen.generateKeyPair()
                privFile.writeBytes(pair.private.encoded)
                pubFile.writeBytes(pair.public.encoded)
                pair
            }

            val spkiDER = kp.public.encoded
            val deviceId = sha256Hex(spkiDER)
            val pubB64 = Base64.getEncoder().encodeToString(spkiDER)

            val minRemainingMs = 15L * 86_400_000L
            val existingCert = if (certFile.exists()) {
                runCatching {
                    val cf = CertificateFactory.getInstance("X.509")
                    val loaded = certFile.inputStream().use { cf.generateCertificate(it) as X509Certificate }
                    val verified = extractPeerIdentity(loaded)
                    if (verified != null &&
                        verified.deviceId == deviceId &&
                        verified.publicKeyB64 == pubB64 &&
                        loaded.notAfter.time - System.currentTimeMillis() > minRemainingMs
                    ) loaded else null
                }.getOrNull()
            } else null

            val cert = existingCert ?: generateBoundCertificate(kp, deviceId).also {
                certFile.writeBytes(it.encoded)
            }
            val certHash = sha256Hex(cert.encoded)
            return BridgeIdentity(deviceId, pubB64, certHash, kp, cert)
        }

        fun extractPeerIdentity(cert: X509Certificate): VerifiedPeerCert? {
            val validSig = runCatching {
                cert.checkValidity()
                cert.verify(cert.publicKey)
                true
            }.getOrDefault(false)
            if (!validSig) return null
            val spkiDER = cert.publicKey.encoded
            val expectedId = sha256Hex(spkiDER)
            val expectedUri = "bridge://$expectedId"
            val hasSan = extractSanUris(cert).contains(expectedUri)
            if (!hasSan) return null
            return VerifiedPeerCert(
                deviceId = expectedId,
                certSha256 = sha256Hex(cert.encoded),
                publicKeyB64 = Base64.getEncoder().encodeToString(spkiDER),
            )
        }

        internal fun extractSanUris(cert: X509Certificate): List<String> {
            val fromJca = runCatching {
                cert.subjectAlternativeNames?.mapNotNull { entry ->
                    if (entry.size >= 2 && entry[0] == 6) entry[1] as? String else null
                }
            }.getOrNull().orEmpty()
            if (fromJca.isNotEmpty()) return fromJca

            // Fallback: parse raw ASN.1 SAN extension directly via BouncyCastle.
            // Some stricter JCA/OpenJDK builds (e.g. Temurin 17.0.21) reject 64-char hex
            // bridge://<deviceId> URI hosts when decoding SANs via X509CertImpl/DNSName.
            return extractSanUrisFromRawExtension(cert)
        }

        internal fun extractSanUrisFromRawExtension(cert: X509Certificate): List<String> = runCatching {
            val rawExt = cert.getExtensionValue(Extension.subjectAlternativeName.id) ?: return@runCatching emptyList()
            val octets = ASN1OctetString.getInstance(rawExt).octets
            val generalNames = GeneralNames.getInstance(octets)
            generalNames.names
                .filter { it.tagNo == GeneralName.uniformResourceIdentifier }
                .map { it.name.toString() }
        }.getOrDefault(emptyList())

        fun deriveSAS(fpA: String, fpB: String, nonceA: String, nonceB: String): String {
            var a = "$fpA:$nonceA"
            var b = "$fpB:$nonceB"
            if (a > b) {
                val tmp = a; a = b; b = tmp
            }
            val ikm = "$a|$b".toByteArray(Charsets.UTF_8)
            val info = "bridge-v1-sas-confirmation".toByteArray(Charsets.UTF_8)

            val extractMac = Mac.getInstance("HmacSHA256")
            extractMac.init(SecretKeySpec(ByteArray(32), "HmacSHA256"))
            val prk = extractMac.doFinal(ikm)

            val expandMac = Mac.getInstance("HmacSHA256")
            expandMac.init(SecretKeySpec(prk, "HmacSHA256"))
            expandMac.update(info)
            expandMac.update(0x01)
            val okm = expandMac.doFinal()

            val num = ((okm[0].toLong() and 0xFF) shl 24 or
                ((okm[1].toLong() and 0xFF) shl 16) or
                ((okm[2].toLong() and 0xFF) shl 8) or
                (okm[3].toLong() and 0xFF)) % 1_000_000L
            return "%06d".format(num)
        }

        fun randomNonceHex(byteLen: Int = 16): String {
            val buf = ByteArray(byteLen)
            SecureRandom().nextBytes(buf)
            return buf.joinToString("") { "%02x".format(it) }
        }

        fun sha256Hex(bytes: ByteArray): String =
            MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }

        private fun generateBoundCertificate(kp: KeyPair, deviceId: String): X509Certificate {
            val now = Date(System.currentTimeMillis() - 300_000L)
            val expiry = Date(now.time + 365L * 86_400_000L)
            val serial = BigInteger(128, SecureRandom())
            val subject = X500Name("CN=Bridge Device ${deviceId.take(12)}, O=Bridge Local Connectivity")
            val builder = JcaX509v3CertificateBuilder(subject, serial, now, expiry, subject, kp.public)
            val san = GeneralNames(GeneralName(GeneralName.uniformResourceIdentifier, "bridge://$deviceId"))
            builder.addExtension(Extension.subjectAlternativeName, false, san)
            val signer = JcaContentSignerBuilder("SHA256withECDSA").build(kp.private)
            return JcaX509CertificateConverter().getCertificate(builder.build(signer))
        }
    }

    fun shortFingerprint(): String {
        val u = deviceId.uppercase().take(16)
        return listOf(u.substring(0, 4), u.substring(4, 8), u.substring(8, 12), u.substring(12, 16)).joinToString(" · ")
    }

    fun signAsn1(payload: ByteArray): ByteArray {
        val sig = java.security.Signature.getInstance("SHA256withECDSA")
        sig.initSign(keyPair.private)
        sig.update(payload)
        return sig.sign()
    }

    /**
     * Builds an SSLContext + TrustManager enforcing TLS 1.3 certificate pinning against
     * expectedCertSha256 and bridge:// SAN binding.
     */
    fun buildPinnedSSLContext(
        expectedDeviceId: String?,
        expectedCertSha256: String?,
        onPeerVerified: ((VerifiedPeerCert) -> Unit)? = null,
    ): Pair<SSLContext, X509TrustManager> {
        val ks = java.security.KeyStore.getInstance(java.security.KeyStore.getDefaultType())
        ks.load(null, null)
        ks.setKeyEntry("bridge", keyPair.private, CharArray(0), arrayOf(certificate))
        val kmf = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm())
        kmf.init(ks, CharArray(0))

        val tm = object : X509TrustManager {
            override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {
                verifyChain(chain)
            }

            override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
                verifyChain(chain)
            }

            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()

            private fun verifyChain(chain: Array<out X509Certificate>?) {
                val leaf = chain?.firstOrNull() ?: throw java.security.cert.CertificateException("Missing peer TLS certificate")
                leaf.checkValidity()
                val verified = extractPeerIdentity(leaf)
                    ?: throw java.security.cert.CertificateException("Peer certificate missing matching bridge:// SAN")
                if (!expectedCertSha256.isNullOrBlank() && !verified.certSha256.equals(expectedCertSha256, ignoreCase = true)) {
                    throw java.security.cert.CertificateException("Certificate pin mismatch")
                }
                if (!expectedDeviceId.isNullOrBlank() && verified.deviceId != expectedDeviceId) {
                    throw java.security.cert.CertificateException("Peer device identity mismatch")
                }
                onPeerVerified?.invoke(verified)
            }
        }

        val ctx = SSLContext.getInstance("TLSv1.3")
        ctx.init(kmf.keyManagers, arrayOf(tm), SecureRandom())
        return ctx to tm
    }

    fun buildServerSocketFactory(): SSLServerSocketFactory {
        val (ctx, _) = buildPinnedSSLContext(null, null)
        return ctx.serverSocketFactory
    }
}
