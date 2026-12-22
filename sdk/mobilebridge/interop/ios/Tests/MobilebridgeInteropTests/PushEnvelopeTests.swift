import Foundation
import Security
import XCTest

@testable import MobilebridgeInterop

/// The Notification Service Extension opens the envelopes that a computer seals (US-022). The Go
/// suite of `internal/mobilepush` and the Android harness read the same file.
final class PushEnvelopeTests: XCTestCase {
    private struct Vector: Decodable {
        let private_jwk: [String: String]
        let envelope: String
        let title: String
        let body: String
        let unreadable: [String: String]
    }

    private func vector() throws -> Vector {
        let url = try XCTUnwrap(Bundle.module.url(forResource: "push-envelope", withExtension: "json"))
        return try JSONDecoder().decode(Vector.self, from: Data(contentsOf: url))
    }

    /// The simulator app also uses a software key. The Secure Enclave gives the same secret.
    private func privateKey(_ jwk: [String: String]) throws -> SecKey {
        var point = Data([0x04])
        for name in ["x", "y", "d"] {
            let text = try XCTUnwrap(jwk[name])
                .replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
            point += try XCTUnwrap(Data(base64Encoded: text + "="))
        }
        let attributes: [String: Any] = [
            kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
            kSecAttrKeyClass as String: kSecAttrKeyClassPrivate,
        ]
        return try XCTUnwrap(SecKeyCreateWithData(point as CFData, attributes as CFDictionary, nil))
    }

    func testOpensTheTextOfAComputer() throws {
        let vector = try vector()
        let text = try PushEnvelope.open(vector.envelope, with: privateKey(vector.private_jwk))
        XCTAssertEqual(text.title, vector.title)
        XCTAssertEqual(text.body, vector.body)
    }

    func testRefusesEveryOtherEnvelope() throws {
        let vector = try vector()
        let key = try privateKey(vector.private_jwk)
        XCTAssertFalse(vector.unreadable.isEmpty)
        for (name, envelope) in vector.unreadable {
            XCTAssertThrowsError(try PushEnvelope.open(envelope, with: key), name)
        }
    }
}
