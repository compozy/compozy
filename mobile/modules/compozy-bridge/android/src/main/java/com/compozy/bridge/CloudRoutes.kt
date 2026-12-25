package com.compozy.bridge

/**
 * Cloud routes that JavaScript may call through `cloudFetch`. The list is the cloud's mobile
 * operation set without the routes that return or consume a credential: sign-in, session refresh
 * and logout, re-authentication, and computer grants. Native code calls those itself.
 * Keep it equal to ios/CloudRoutes.swift.
 */
object CloudRoutes {
  private val PLAIN_SEGMENT = Regex("^[A-Za-z0-9._~-]+$")
  private val allowed = listOf(
    "GET" to "v1/account",
    "DELETE" to "v1/account",
    "GET" to "v1/devices",
    "GET" to "v1/devices/{id}",
    "DELETE" to "v1/devices/{id}",
    "PUT" to "v1/devices/self/push",
    "DELETE" to "v1/devices/self/push",
    "GET" to "v1/computers",
    "POST" to "v1/billing/store-purchase-intent",
    "POST" to "v1/billing/store-sync",
  ).map { (method, route) -> method to route.split("/") }

  /**
   * True for an exact route match. The path has only plain segments, so a dot segment, an empty
   * segment, or a percent escape cannot reach another route after URL normalization.
   */
  fun allowsJavaScript(method: String, path: String): Boolean {
    if (!path.startsWith("/") || path.contains("#")) return false
    val segments = path.substringBefore("?").drop(1).split("/")
    if (segments.any { it == "." || it == ".." || !PLAIN_SEGMENT.matches(it) }) return false
    return allowed.any { (candidate, route) ->
      candidate == method && route.size == segments.size &&
        route.zip(segments).all { (want, got) -> want == "{id}" || want == got }
    }
  }
}
