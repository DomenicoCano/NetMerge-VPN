#include "jni_helpers.h"
#include <stddef.h>

static JavaVM *g_jvm = NULL;
static jclass g_bridge_cls = NULL;
static jmethodID g_protect_mid = NULL;
static jmethodID g_owner_uid_mid = NULL;

JNIEXPORT jint JNICALL JNI_OnLoad(JavaVM *vm, void *reserved) {
    (void)reserved;
    g_jvm = vm;
    JNIEnv *env = NULL;
    if ((*vm)->GetEnv(vm, (void**)&env, JNI_VERSION_1_6) != JNI_OK) {
        return JNI_ERR;
    }
    jclass cls = (*env)->FindClass(env, "com/netmerge/vpn/core/GoBridge");
    if (cls == NULL) {
        return JNI_ERR;
    }
    g_bridge_cls = (jclass)(*env)->NewGlobalRef(env, cls);
    (*env)->DeleteLocalRef(env, cls);
    g_protect_mid = (*env)->GetStaticMethodID(env, g_bridge_cls, "protectSocket", "(I)Z");
    g_owner_uid_mid = (*env)->GetStaticMethodID(env, g_bridge_cls, "resolveOwnerUid", "(ILjava/lang/String;ILjava/lang/String;I)I");
    return JNI_VERSION_1_6;
}

static int get_jni_env(JNIEnv **env_out, int *attached_out) {
    *attached_out = 0;
    if (g_jvm == NULL) return -1;
    jint res = (*g_jvm)->GetEnv(g_jvm, (void**)env_out, JNI_VERSION_1_6);
    if (res == JNI_EDETACHED) {
        if ((*g_jvm)->AttachCurrentThread(g_jvm, env_out, NULL) != 0) {
            return -1;
        }
        *attached_out = 1;
        return 0;
    }
    return (res == JNI_OK) ? 0 : -1;
}

static void release_jni_env(int attached) {
    if (attached && g_jvm != NULL) {
        (*g_jvm)->DetachCurrentThread(g_jvm);
    }
}

int nm_jni_protect_socket(int fd) {
    if (g_bridge_cls == NULL || g_protect_mid == NULL) return 1;
    JNIEnv *env = NULL;
    int attached = 0;
    if (get_jni_env(&env, &attached) != 0) return 1;
    jboolean ok = (*env)->CallStaticBooleanMethod(env, g_bridge_cls, g_protect_mid, (jint)fd);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        ok = JNI_FALSE;
    }
    release_jni_env(attached);
    return ok == JNI_TRUE ? 1 : 0;
}

int nm_jni_resolve_owner_uid(int proto, const char *src_ip, int src_port, const char *dst_ip, int dst_port) {
    if (g_bridge_cls == NULL || g_owner_uid_mid == NULL) return -1;
    JNIEnv *env = NULL;
    int attached = 0;
    if (get_jni_env(&env, &attached) != 0) return -1;
    jstring jsrc = (*env)->NewStringUTF(env, src_ip ? src_ip : "");
    jstring jdst = (*env)->NewStringUTF(env, dst_ip ? dst_ip : "");
    jint uid = (*env)->CallStaticIntMethod(
        env, g_bridge_cls, g_owner_uid_mid,
        (jint)proto, jsrc, (jint)src_port, jdst, (jint)dst_port
    );
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        uid = -1;
    }
    if (jsrc) (*env)->DeleteLocalRef(env, jsrc);
    if (jdst) (*env)->DeleteLocalRef(env, jdst);
    release_jni_env(attached);
    return (int)uid;
}

const char* nm_jni_get_utf(JNIEnv *env, jstring s) {
    if (s == NULL) return NULL;
    return (*env)->GetStringUTFChars(env, s, NULL);
}

void nm_jni_release_utf(JNIEnv *env, jstring s, const char *c) {
    if (s != NULL && c != NULL) {
        (*env)->ReleaseStringUTFChars(env, s, c);
    }
}

jstring nm_jni_new_utf(JNIEnv *env, const char *c) {
    return (*env)->NewStringUTF(env, c ? c : "");
}
