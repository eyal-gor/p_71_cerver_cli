package ai.cerver.net

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.VpnService
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat

// "Cerver is off": while you're signed in and the phone isn't on your network,
// a notification says so with a Connect button. It shows when the app goes to
// the background off, when the connection drops, and after the phone restarts;
// it goes away as soon as you're connected or open the app.

object Connection {
    private const val CHANNEL = "connection"
    private const val ID = 4201
    const val CONNECT = "ai.cerver.net.CONNECT"
    @Volatile var appVisible = false

    fun showOff(ctx: Context) {
        val nm = ctx.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL, "Connection to your computers", NotificationManager.IMPORTANCE_DEFAULT))
        val open = PendingIntent.getActivity(
            ctx, ID, Intent(ctx, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val connect = PendingIntent.getBroadcast(
            ctx, ID + 1, Intent(ctx, ConnectReceiver::class.java).setAction(CONNECT),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val n = NotificationCompat.Builder(ctx, CHANNEL)
            .setSmallIcon(R.drawable.ic_cerver_grid)
            .setContentTitle("Cerver is off")
            .setContentText("This phone can't reach your computers.")
            .setContentIntent(open)
            .addAction(0, "Connect", connect)
            .setOnlyAlertOnce(true)
            .setAutoCancel(true)
            .build()
        runCatching { NotificationManagerCompat.from(ctx).notify(ID, n) }
    }

    fun clear(ctx: Context) = runCatching { NotificationManagerCompat.from(ctx).cancel(ID) }
}

/** The notification's Connect button, and the phone restarting. */
class ConnectReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        if (!Net.state.value.signedIn) return
        when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED ->
                if (!Net.state.value.connected) Connection.showOff(ctx)
            Connection.CONNECT -> {
                Connection.clear(ctx)
                // Android's VPN permission already given: connect right here. Otherwise the app asks for it.
                val ok = VpnService.prepare(ctx) == null && runCatching { Net.connect() }.isSuccess
                if (!ok) ctx.startActivity(
                    Intent(ctx, MainActivity::class.java).putExtra("connect", true)
                        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP),
                )
            }
        }
    }
}
