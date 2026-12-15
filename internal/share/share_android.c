//go:build android

#include <jni.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

// Kotlin-часть: io.github.mangareader.app.Share.
#define SHARE_CLASS "io.github.mangareader.app.Share"

static char *exc(JNIEnv *env) {
	if (!(*env)->ExceptionCheck(env)) return NULL;
	(*env)->ExceptionDescribe(env);
	(*env)->ExceptionClear(env);
	return strdup("Java exception (see logcat)");
}

// shareClass — класс приложения через загрузчик классов Activity: из потока
// Go FindClass его не видит.
static jclass shareClass(JNIEnv *env, jobject ctx) {
	jclass ctxCls = (*env)->GetObjectClass(env, ctx);
	jmethodID getCL = (*env)->GetMethodID(env, ctxCls, "getClassLoader", "()Ljava/lang/ClassLoader;");
	jobject cl = (*env)->CallObjectMethod(env, ctx, getCL);
	jclass clCls = (*env)->FindClass(env, "java/lang/ClassLoader");
	jmethodID load = (*env)->GetMethodID(env, clCls, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;");
	jstring name = (*env)->NewStringUTF(env, SHARE_CLASS);
	jclass cls = (jclass)(*env)->CallObjectMethod(env, cl, load, name);
	(*env)->DeleteLocalRef(env, name);
	return cls;
}

// result — строка ошибки Kotlin ("" — успех) или NULL.
static char *result(JNIEnv *env, jstring res) {
	char *e = exc(env);
	if (e != NULL) return e;
	if (res == NULL) return NULL;
	const char *s = (*env)->GetStringUTFChars(env, res, NULL);
	char *out = (s != NULL && s[0]) ? strdup(s) : NULL;
	if (s != NULL) (*env)->ReleaseStringUTFChars(env, res, s);
	return out;
}

// shShareFiles: Share.shareFiles(ctx, paths[], mime).
char *shShareFiles(uintptr_t envp, uintptr_t ctxp, const char **paths, int n, const char *mime) {
	JNIEnv *env = (JNIEnv *)envp;
	jobject ctx = (jobject)ctxp;
	jclass cls = shareClass(env, ctx);
	if (cls == NULL || (*env)->ExceptionCheck(env)) return exc(env);
	jmethodID m = (*env)->GetStaticMethodID(env, cls, "shareFiles",
		"(Landroid/content/Context;[Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;");
	if (m == NULL) return exc(env);
	jclass strCls = (*env)->FindClass(env, "java/lang/String");
	jobjectArray arr = (*env)->NewObjectArray(env, n, strCls, NULL);
	for (int i = 0; i < n; i++) {
		jstring s = (*env)->NewStringUTF(env, paths[i]);
		(*env)->SetObjectArrayElement(env, arr, i, s);
		(*env)->DeleteLocalRef(env, s);
	}
	jstring jm = (*env)->NewStringUTF(env, mime);
	jstring res = (jstring)(*env)->CallStaticObjectMethod(env, cls, m, ctx, arr, jm);
	(*env)->DeleteLocalRef(env, jm);
	(*env)->DeleteLocalRef(env, arr);
	return result(env, res);
}

// shShareText: Share.shareText(ctx, subject, text).
char *shShareText(uintptr_t envp, uintptr_t ctxp, const char *subject, const char *text) {
	JNIEnv *env = (JNIEnv *)envp;
	jobject ctx = (jobject)ctxp;
	jclass cls = shareClass(env, ctx);
	if (cls == NULL || (*env)->ExceptionCheck(env)) return exc(env);
	jmethodID m = (*env)->GetStaticMethodID(env, cls, "shareText",
		"(Landroid/content/Context;Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;");
	if (m == NULL) return exc(env);
	jstring js = (*env)->NewStringUTF(env, subject);
	jstring jx = (*env)->NewStringUTF(env, text);
	jstring res = (jstring)(*env)->CallStaticObjectMethod(env, cls, m, ctx, js, jx);
	(*env)->DeleteLocalRef(env, js);
	(*env)->DeleteLocalRef(env, jx);
	return result(env, res);
}
