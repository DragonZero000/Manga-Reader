package io.github.mangareader.app

import android.app.Activity
import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.util.Log
import androidx.core.content.FileProvider
import java.io.File
import java.util.concurrent.CountDownLatch

/**
 * Системное меню «Поделиться» (Go: internal/share): файлы и изображения —
 * ACTION_SEND с content URI FileProvider (кэш-папка приложения), текст — как
 * в DevReport.share. Методы возвращают "" при успехе, иначе текст ошибки.
 */
object Share {
    private const val TAG = "MangaShare"

    private fun authority(ctx: Context) = ctx.packageName + ".fileprovider"

    /**
     * Выполняет block в UI-потоке и дожидается завершения: ошибка открытия
     * выборщика доходит до Go (честный toast), сам выборщик момент передачи
     * получателю не сообщает.
     */
    private inline fun onUiAndWait(activity: Activity, crossinline block: () -> Unit): String? {
        val latch = CountDownLatch(1)
        var failure: String? = null
        activity.runOnUiThread {
            try {
                block()
            } catch (e: Exception) {
                Log.w(TAG, "share", e)
                failure = e.toString()
            } finally {
                latch.countDown()
            }
        }
        latch.await()
        return failure
    }

    /** ACTION_SEND / ACTION_SEND_MULTIPLE с файлами [files] и MIME-типом [mime]. */
    @JvmStatic
    fun shareFiles(ctx: Context, files: Array<String>, mime: String): String {
        return try {
            if (files.isEmpty()) return "no files to share"
            val activity = ctx as? Activity ?: return "no Activity"
            val uris = ArrayList<Uri>()
            for (path in files) {
                val f = File(path)
                if (!f.exists()) return "file not found: $path"
                uris.add(FileProvider.getUriForFile(ctx, authority(ctx), f))
            }
            val subject = File(files[0]).name
            onUiAndWait(activity) {
                val send = if (uris.size == 1) {
                    Intent(Intent.ACTION_SEND).apply {
                        type = mime
                        putExtra(Intent.EXTRA_STREAM, uris[0])
                        putExtra(Intent.EXTRA_SUBJECT, subject)
                        clipData = ClipData.newRawUri(subject, uris[0])
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    }
                } else {
                    Intent(Intent.ACTION_SEND_MULTIPLE).apply {
                        type = mime
                        putParcelableArrayListExtra(Intent.EXTRA_STREAM, uris)
                        clipData = ClipData.newUri(ctx.contentResolver, subject, uris[0])
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    }
                }
                activity.startActivity(
                    Intent.createChooser(send, ctx.getString(R.string.share_chooser))
                )
            } ?: ""
        } catch (e: Exception) {
            Log.w(TAG, "share files", e)
            e.toString()
        }
    }

    /** Системное меню «Поделиться» с текстом. */
    @JvmStatic
    fun shareText(ctx: Context, subject: String, text: String): String {
        val activity = ctx as? Activity ?: return "no Activity"
        return onUiAndWait(activity) {
            val send = Intent(Intent.ACTION_SEND).apply {
                type = "text/plain"
                putExtra(Intent.EXTRA_SUBJECT, subject)
                putExtra(Intent.EXTRA_TEXT, text)
            }
            activity.startActivity(Intent.createChooser(send, subject))
        } ?: ""
    }
}
