// IT-031 Android interop harness. CI copies build/android/mobilebridge.aar to libs/ before the run.
pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "mobilebridge-interop"
