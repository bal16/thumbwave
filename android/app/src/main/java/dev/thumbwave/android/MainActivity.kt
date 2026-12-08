package dev.thumbwave.android

import android.graphics.Color as AndroidColor
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.mutableStateOf
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.lifecycle.lifecycleScope
import dev.thumbwave.android.input.ControllerInputMapper
import dev.thumbwave.android.input.ControllerSnapshot
import dev.thumbwave.android.input.InputTransmitter
import dev.thumbwave.android.session.SessionController
import dev.thumbwave.android.ui.ControllerScreen

class MainActivity : ComponentActivity() {

    private val mapper = ControllerInputMapper()
    private val snapshotState = mutableStateOf(ControllerSnapshot.NEUTRAL)

    // Wired to SessionController when pairing/session UI is connected in T1.14.
    private var sessionController: SessionController? = null
    private lateinit var transmitter: InputTransmitter

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT),
        )
        configureImmersiveBars()

        transmitter = InputTransmitter(
            scope = lifecycleScope,
            send = { snap ->
                sessionController?.sendInput(
                    buttons = snap.buttons,
                    lx = snap.lx,
                    ly = snap.ly,
                    rx = snap.rx,
                    ry = snap.ry,
                    lt = snap.lt,
                    rt = snap.rt,
                )
            },
        )

        setContent {
            MaterialTheme(colorScheme = darkColorScheme()) {
                ControllerScreen(
                    mapper = mapper,
                    snapshotState = snapshotState,
                    onSnapshotChanged = { next ->
                        snapshotState.value = next
                        transmitter.update(next)
                    },
                )
            }
        }
    }

    override fun onResume() {
        super.onResume()
        sessionController?.onResume()
        transmitter.start()
    }

    override fun onPause() {
        val neutral = mapper.onCancel()
        snapshotState.value = neutral
        transmitter.resetToNeutral()
        transmitter.stop()
        sessionController?.onPause()
        super.onPause()
    }

    override fun onStop() {
        sessionController?.onStop()
        super.onStop()
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) {
            configureImmersiveBars()
        }
    }

    private fun configureImmersiveBars() {
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        controller.systemBarsBehavior =
            WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        controller.hide(WindowInsetsCompat.Type.systemBars())
    }
}
