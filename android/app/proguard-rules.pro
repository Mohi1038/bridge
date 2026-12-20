# Bridge Android ProGuard / R8 keep rules

# Preserve BouncyCastle crypto providers and ASN.1/X.509 classes used for TLS 1.3 & mTLS identity
-keep class org.bouncycastle.** { *; }
-dontwarn org.bouncycastle.**

# Preserve ML Kit document scanner and bundled Latin OCR classes
-keep class com.google.mlkit.** { *; }
-keep class com.google.android.gms.internal.mlkit_** { *; }
-dontwarn com.google.mlkit.**
-dontwarn com.google.android.gms.**

# OkHttp / Okio optional platform classes
-dontwarn okhttp3.**
-dontwarn okio.**
-dontwarn org.conscrypt.**
-dontwarn org.openjsse.**

# Bridge data models and protocol records
-keep class dev.bridge.app.data.** { *; }
