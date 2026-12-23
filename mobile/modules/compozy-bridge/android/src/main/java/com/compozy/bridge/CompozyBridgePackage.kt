package com.compozy.bridge

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.core.app.OnNewIntentProvider
import expo.modules.core.interfaces.Package
import expo.modules.core.interfaces.ReactActivityLifecycleListener
import java.lang.ref.WeakReference

/** Expo finds this class by the name of its file. */
class CompozyBridgePackage : Package {
  override fun createReactActivityLifecycleListeners(activityContext: Context?): List<ReactActivityLifecycleListener> =
    listOf(LatestIntentListener())
}

/**
 * Keeps the last intent of the activity, so `Linking.getInitialURL` gives the link of a tap.
 *
 * Android can end the process of an app that stays in the list of recent apps. A tap on a
 * notification then restores the activity with its old intent, and gives the link to `onNewIntent`
 * before JavaScript runs. React Native drops that link.
 */
private class LatestIntentListener : ReactActivityLifecycleListener {
  private var current = WeakReference<Activity>(null)

  override fun onCreate(activity: Activity?, savedInstanceState: Bundle?) {
    if (activity == null) return
    current = WeakReference(activity)
    // `expo-updates` delays the start of React Native. Expo calls no `onNewIntent` below until then.
    (activity as? OnNewIntentProvider)?.addOnNewIntentListener { activity.intent = it }
  }

  override fun onNewIntent(intent: Intent?): Boolean {
    if (intent != null) current.get()?.intent = intent
    return false
  }
}
