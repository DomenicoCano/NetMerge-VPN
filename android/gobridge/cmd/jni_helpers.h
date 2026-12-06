#ifndef NETMERGE_JNI_HELPERS_H
#define NETMERGE_JNI_HELPERS_H

#include <jni.h>

int nm_jni_protect_socket(int fd);
int nm_jni_resolve_owner_uid(int proto, const char *src_ip, int src_port, const char *dst_ip, int dst_port);
const char *nm_jni_get_utf(JNIEnv *env, jstring s);
void nm_jni_release_utf(JNIEnv *env, jstring s, const char *c);
jstring nm_jni_new_utf(JNIEnv *env, const char *c);

#endif
