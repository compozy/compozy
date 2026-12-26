require 'json'

package = JSON.parse(File.read(File.join(__dir__, '..', 'package.json')))

Pod::Spec.new do |s|
  s.name = 'CompozyBridge'
  s.version = package['version']
  s.summary = package['description']
  s.description = 'Secure Enclave device keys, Keychain cloud token custody, provider sign-in, and the gomobile transport for the CompozyOS phone app.'
  s.author = 'Compozy'
  s.homepage = 'https://compozy.com'
  s.license = { :type => 'Proprietary' }
  s.platform = :ios, '17.4'
  s.swift_version = '5.9'
  s.source = { :path => '.' }
  s.static_framework = true
  s.dependency 'ExpoModulesCore'
  s.frameworks = 'AuthenticationServices', 'LocalAuthentication', 'Security', 'CryptoKit'
  # The Go net package in Mobilebridge.xcframework calls libresolv, and a static framework does not
  # link it.
  s.libraries = 'resolv'
  s.source_files = '*.swift'
  # Mobilebridge.xcframework is built from sdk/mobilebridge by the mobilebridge CI job.
  # scripts/link-mobilebridge.mjs copies it here before `pod install` (see README.md).
  s.vendored_frameworks = 'Frameworks/Mobilebridge.xcframework'
end
