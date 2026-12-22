import Foundation
import Mobilebridge
import MobilebridgeInterop
import XCTest

/// IT-031 (iOS): the bound framework mints with a Security-framework signer and calls
/// GET /api/sessions on the CI tunnel fixture. It also prints the S2 gate timings.
final class MobilebridgeInteropTests: XCTestCase {
    private struct MissingFixture: Error, CustomStringConvertible {
        let description = "Set TEST_RUNNER_FIXTURE_* to the tunnelfixture manifest values."
    }

    private struct Fixture {
        let origin: String
        let pin: String
        let computer: String
        let grant: String
    }

    private func fixture() throws -> Fixture {
        let env = ProcessInfo.processInfo.environment
        guard let origin = env["FIXTURE_ORIGIN"], let pin = env["FIXTURE_PIN"],
              let computer = env["FIXTURE_COMPUTER"], let grant = env["FIXTURE_GRANT"] else {
            // A skip would let CI pass without IT-031.
            throw MissingFixture()
        }
        return Fixture(origin: origin, pin: pin, computer: computer, grant: grant)
    }

    private func newClient(_ fixture: Fixture) throws -> MobilebridgeClient {
        let client = MobilebridgeNewClient(try KeychainSigner.generate(), StaticGrantSource(grant: fixture.grant))
        return try XCTUnwrap(client)
    }

    private func listSessions(_ client: MobilebridgeClient, _ fixture: Fixture) throws -> Int {
        let request = try JSONSerialization.data(withJSONObject: ["method": "GET", "path": "/api/sessions"])
        let data = try client.request(fixture.computer, requestJSON: request)
        let result = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        return try XCTUnwrap(result["status"] as? Int)
    }

    func testMintAndListSessions() throws {
        let fixture = try fixture()
        let client = try newClient(fixture)
        defer { client.forget() }
        try client.connect(fixture.computer, origin: fixture.origin, rootPin: fixture.pin)
        XCTAssertEqual(try listSessions(client, fixture), 200)
    }

    func testGateTimings() throws {
        let fixture = try fixture()
        var cold: [Double] = []
        for _ in 0..<10 {
            let client = try newClient(fixture)
            let start = Date()
            try client.connect(fixture.computer, origin: fixture.origin, rootPin: fixture.pin)
            cold.append(Date().timeIntervalSince(start) * 1000)
            client.forget()
        }
        let client = try newClient(fixture)
        defer { client.forget() }
        try client.connect(fixture.computer, origin: fixture.origin, rootPin: fixture.pin)
        var resume: [Double] = []
        for _ in 0..<10 {
            client.suspend()
            let start = Date()
            XCTAssertEqual(try listSessions(client, fixture), 200)
            resume.append(Date().timeIntervalSince(start) * 1000)
        }
        print("MOBILEBRIDGE_GATE platform=ios metric=cold_connect_ms p50=\(Self.median(cold))")
        print("MOBILEBRIDGE_GATE platform=ios metric=resume_ms p50=\(Self.median(resume))")
    }

    private static func median(_ values: [Double]) -> String {
        let sorted = values.sorted()
        return String(format: "%.1f", sorted[sorted.count / 2])
    }
}
