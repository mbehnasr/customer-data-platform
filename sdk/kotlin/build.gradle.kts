// CDP Android SDK. Publishable to Maven/JitPack.
plugins {
    id("com.android.library") version "8.5.0"
    kotlin("android") version "2.0.0"
}

android {
    namespace = "com.cdp.sdk"
    compileSdk = 34
    defaultConfig { minSdk = 21 }
}

dependencies {
    // Uses android.util + org.json + java.net (all in the platform); no extra deps.
}
