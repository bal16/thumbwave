package dev.thumbwave.android.ui

import android.content.Context
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning

/**
 * Thin zero-permission wrapper around Google Code Scanner (ML Kit) for scanning `thumbwave://pair`
 * QR codes. Devices without Google Play Services fall back to manual URI paste on [ConnectScreen].
 */
object QrPairingScanner {
    fun scan(
        context: Context,
        onResult: (String) -> Unit,
        onError: (String) -> Unit,
    ) {
        try {
            val options = GmsBarcodeScannerOptions.Builder()
                .setBarcodeFormats(Barcode.FORMAT_QR_CODE)
                .enableAutoZoom()
                .build()
            val scanner = GmsBarcodeScanning.getClient(context, options)
            scanner.startScan()
                .addOnSuccessListener { barcode ->
                    val raw = barcode.rawValue
                    if (raw.isNullOrBlank()) {
                        onError("QR code did not contain a pairing URI.")
                    } else {
                        onResult(raw)
                    }
                }
                .addOnFailureListener { err ->
                    onError(
                        err.localizedMessage?.takeIf { it.isNotBlank() }
                            ?: "QR scanner unavailable. Paste the thumbwave://pair URI manually.",
                    )
                }
        } catch (t: Throwable) {
            onError(
                t.localizedMessage?.takeIf { it.isNotBlank() }
                    ?: "QR scanner unavailable. Paste the thumbwave://pair URI manually.",
            )
        }
    }
}
