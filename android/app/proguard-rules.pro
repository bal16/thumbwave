# Thumbwave R8 rules.
# The default optimizer rules come from
# getDefaultProguardFile("proguard-android-optimize.txt") in build.gradle.kts,
# and libraries ship their own consumer rules (Compose, DataStore, GMS).
# The rules below are the recommended kotlinx.serialization keeps: generated
# serializers and companions of @Serializable classes (protocol Control and
# ProfileSync messages, DataStore models) must survive R8 intact.

-keepattributes *Annotation*, InnerClasses, Signature
-dontnote kotlinx.serialization**

-if @kotlinx.serialization.Serializable class * {
    *;
}
-keep @kotlinx.serialization.Serializable class * {
    *;
}

-if @kotlinx.serialization.Serializable class ** {
    *** Companion;
}
-keepclassmembers class **$Companion {
    *;
}

-if @kotlinx.serialization.Serializable class **$serializer {
    *;
}
-keepclassmembers class **$serializer {
    *;
}
