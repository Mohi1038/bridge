import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

val releaseStoreFile = providers.environmentVariable("BRIDGE_ANDROID_KEYSTORE_FILE").orNull
val releaseStorePassword = providers.environmentVariable("BRIDGE_ANDROID_STORE_PASSWORD").orNull
val releaseKeyAlias = providers.environmentVariable("BRIDGE_ANDROID_KEY_ALIAS").orNull
val releaseKeyPassword = providers.environmentVariable("BRIDGE_ANDROID_KEY_PASSWORD").orNull
val releaseSigningConfigured = listOf(
    releaseStoreFile,
    releaseStorePassword,
    releaseKeyAlias,
    releaseKeyPassword,
).all { !it.isNullOrBlank() }
val releaseVersionRaw = providers.environmentVariable("BRIDGE_RELEASE_VERSION").orNull
    ?.takeIf { it.startsWith("v") }
    ?.removePrefix("v")
val appVersionName = releaseVersionRaw?.takeIf { Regex("""^\d+\.\d+\.\d+$""").matches(it) } ?: "0.3.0"
val appVersionCode = appVersionName.split('.').let { parts ->
    val major = parts.getOrNull(0)?.toIntOrNull() ?: 0
    val minor = parts.getOrNull(1)?.toIntOrNull() ?: 2
    val patch = parts.getOrNull(2)?.toIntOrNull() ?: 1
    major * 100_000 + minor * 1_000 + patch * 10
}

if (gradle.startParameter.taskNames.any { it.contains("release", ignoreCase = true) } && !releaseSigningConfigured) {
    throw GradleException("Android release builds require BRIDGE_ANDROID_KEYSTORE_FILE, BRIDGE_ANDROID_STORE_PASSWORD, BRIDGE_ANDROID_KEY_ALIAS, and BRIDGE_ANDROID_KEY_PASSWORD.")
}

android {
    namespace = "dev.bridge.app"
    compileSdk {
        version = release(37) {
            minorApiLevel = 1
        }
    }

    defaultConfig {
        applicationId = "dev.bridge.app"
        minSdk = 29
        targetSdk = 35
        versionCode = appVersionCode
        versionName = appVersionName

        // Physical Android phones and Apple Silicon emulators are ARM; dropping x86 builds
        // of the bundled OCR native library saves ~23 MB per APK.
        ndk {
            abiFilters += listOf("arm64-v8a", "armeabi-v7a")
        }
    }

    signingConfigs {
        create("release") {
            if (releaseSigningConfigured) {
                storeFile = file(requireNotNull(releaseStoreFile))
                storePassword = releaseStorePassword
                keyAlias = releaseKeyAlias
                keyPassword = releaseKeyPassword
            }
        }
    }

    buildTypes {
        release {
            signingConfig = signingConfigs.getByName("release")
            isMinifyEnabled = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures {
        compose = true
    }
    packaging {
        resources {
            excludes += setOf(
                "META-INF/INDEX.LIST",
                "META-INF/DEPENDENCIES",
                "META-INF/LICENSE*",
                "META-INF/NOTICE*",
                "META-INF/*.SF",
                "META-INF/*.DSA",
                "META-INF/*.RSA",
                "META-INF/versions/*/OSGI-INF/MANIFEST.MF",
            )
        }
    }
}

dependencies {
    implementation(platform("androidx.compose:compose-bom:2026.12.00"))
    implementation("androidx.core:core-ktx:1.20.0")
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-extended")
    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.8.7")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")

    // Networking & TLS 1.3 + Certificate Pinning
    implementation("com.squareup.okhttp3:okhttp:5.5.1")
    implementation("org.bouncycastle:bcpkix-jdk18on:1.87")
    implementation("com.google.zxing:core:3.6.0")

    // CameraX for local QR pairing scanner (zero Play Services)
    val cameraVersion = "1.4.1"
    implementation("androidx.camera:camera-core:$cameraVersion")
    implementation("androidx.camera:camera-camera2:$cameraVersion")
    implementation("androidx.camera:camera-lifecycle:$cameraVersion")
    implementation("androidx.camera:camera-view:$cameraVersion")

    // Document scanning: edge detection, perspective correction, and PDF generation run
    // on-device via Google Play services; OCR uses the bundled (offline) ML Kit Latin model.
    implementation("com.google.android.gms:play-services-mlkit-document-scanner:16.0.0")
    implementation("com.google.mlkit:text-recognition:16.0.1")

    testImplementation("junit:junit:4.13.2")
}

kotlin {
    compilerOptions {
        jvmTarget.set(JvmTarget.JVM_17)
    }
}
