import AuthenticationServices
import Foundation
import UIKit

// Passkeys does what passkey.js does for the console (ADR 30, amended
// 2026-10-17; ADR 64): it carries the bridge's challenge to the phone's own
// passkey prompt and the answer back. The bridge issues each challenge and
// checks each answer; nothing here decides anything. iOS lets the app ask for
// a passkey of a host only when the host names the app in its
// apple-app-site-association file (`nodwyn ui --apple-app`) and the app
// names the host in its associated domains (ios/scripts/build.sh).
@MainActor
final class Passkeys: NSObject, ASAuthorizationControllerDelegate, ASAuthorizationControllerPresentationContextProviding {
    private var continuation: CheckedContinuation<ASAuthorization, Error>?

    // register makes a passkey on this phone with an invitation that may
    // make one, and pairs the device as the person's. It returns the device's
    // token.
    func register(origin: URL, invite: String, device: String) async throws -> String {
        let (options, _) = try await post(origin, "passkey/options", ["invite": .string(invite)], token: nil)
        let provider = ASAuthorizationPlatformPublicKeyCredentialProvider(relyingPartyIdentifier: options["rp_id"].str)
        let request = provider.createCredentialRegistrationRequest(challenge: try unb64(options["challenge"].str), name: device, userID: try unb64(options["user"].str))
        request.displayName = "nodwyn on \(device)"
        request.userVerificationPreference = .required
        request.attestationPreference = .none
        guard let credential = try await perform(request).credential as? ASAuthorizationPlatformPublicKeyCredentialRegistration,
              let attestation = credential.rawAttestationObject else {
            throw PairError("The passkey was not made; nothing was changed.")
        }
        let (authData, spki) = try Attestation.read(attestation)
        let (_, response) = try await post(origin, "passkey/register", [
            "invite": .string(invite),
            "device": .string(device),
            "challenge": options["challenge"],
            "id": .string(b64(credential.credentialID)),
            "client_data": .string(b64(credential.rawClientDataJSON)),
            "authenticator_data": .string(b64(authData)),
            "public_key": .string(b64(spki)),
        ], token: nil)
        return try Self.token(response, origin)
    }

    // signIn signs a new device named device in with a passkey the person
    // already has for this host (synced to this phone, or another's through
    // its code), and returns the device's token.
    func signIn(origin: URL, device: String) async throws -> String {
        let (_, response) = try await assert(origin, device: device, token: nil)
        return try Self.token(response, origin)
    }

    // touch is a paired device's touch of the passkey before a setup change.
    // It returns whether the touch made the device the person's, which needs
    // a new connection to count.
    func touch(origin: URL, token: String) async throws -> Bool {
        let (answer, _) = try await assert(origin, device: nil, token: token)
        return answer["promoted"].bool
    }

    private func assert(_ origin: URL, device: String?, token: String?) async throws -> (JSON, HTTPURLResponse) {
        let (options, _) = try await post(origin, "passkey/options", [:], token: token)
        let provider = ASAuthorizationPlatformPublicKeyCredentialProvider(relyingPartyIdentifier: options["rp_id"].str)
        let request = provider.createCredentialAssertionRequest(challenge: try unb64(options["challenge"].str))
        request.allowedCredentials = try options["credentials"].array.map { ASAuthorizationPlatformPublicKeyCredentialDescriptor(credentialID: try unb64($0.str)) }
        request.userVerificationPreference = .required
        guard let credential = try await perform(request).credential as? ASAuthorizationPlatformPublicKeyCredentialAssertion else {
            throw PairError("The passkey was not used; nothing was changed.")
        }
        var body: [String: JSON] = [
            "challenge": options["challenge"],
            "id": .string(b64(credential.credentialID)),
            "client_data": .string(b64(credential.rawClientDataJSON)),
            "authenticator_data": .string(b64(credential.rawAuthenticatorData)),
            "signature": .string(b64(credential.signature)),
        ]
        if let device { body["device"] = .string(device) }
        return try await post(origin, "passkey/assert", .object(body), token: token)
    }

    private func perform(_ request: ASAuthorizationRequest) async throws -> ASAuthorization {
        let controller = ASAuthorizationController(authorizationRequests: [request])
        controller.delegate = self
        controller.presentationContextProvider = self
        return try await withCheckedThrowingContinuation { c in
            continuation = c
            controller.performRequests()
        }
    }

    nonisolated func authorizationController(controller: ASAuthorizationController, didCompleteWithAuthorization authorization: ASAuthorization) {
        MainActor.assumeIsolated {
            continuation?.resume(returning: authorization)
            continuation = nil
        }
    }

    nonisolated func authorizationController(controller: ASAuthorizationController, didCompleteWithError error: Error) {
        MainActor.assumeIsolated {
            let e = error as NSError
            if e.domain == ASAuthorizationError.errorDomain, e.code == ASAuthorizationError.canceled.rawValue {
                continuation?.resume(throwing: PairError("The passkey was not used; nothing was changed."))
            } else if e.domain == ASAuthorizationError.errorDomain, e.code == ASAuthorizationError.failed.rawValue || e.code == 1004 {
                // iOS refuses a host that does not name this app: the console
                // was not started with --apple-app, or the app was not built
                // for this host.
                continuation?.resume(throwing: PairError("iOS would not use a passkey for this console: \(e.localizedDescription) The console must name this app (nodwyn ui --apple-app) and the app must be built for its host (ios/README.md)."))
            } else {
                continuation?.resume(throwing: error)
            }
            continuation = nil
        }
    }

    nonisolated func presentationAnchor(for controller: ASAuthorizationController) -> ASPresentationAnchor {
        MainActor.assumeIsolated {
            let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
            return scenes.flatMap(\.windows).first { $0.isKeyWindow } ?? ASPresentationAnchor()
        }
    }

    // post is a same-origin JSON POST to the bridge, with the device's
    // sign-in when it has one.
    private func post(_ origin: URL, _ path: String, _ body: JSON, token: String?) async throws -> (JSON, HTTPURLResponse) {
        var request = URLRequest(url: origin.appending(path: path))
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue(Pairing.originString(origin), forHTTPHeaderField: "Origin")
        if let token { request.setValue("\(Pairing.deviceCookie)=\(token)", forHTTPHeaderField: "Cookie") }
        request.httpBody = body.data()
        let (data, response) = try await Pairing.session.data(for: request)
        guard let http = response as? HTTPURLResponse else { throw PairError("The console did not answer.") }
        if !(200..<300).contains(http.statusCode) {
            let text = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
            throw PairError(text.isEmpty ? "The passkey was not accepted." : text)
        }
        return (JSON.parse(data) ?? [:], http)
    }

    private static func token(_ http: HTTPURLResponse, _ origin: URL) throws -> String {
        let cookies = HTTPCookie.cookies(withResponseHeaderFields: http.allHeaderFields as? [String: String] ?? [:], for: origin)
        guard let cookie = cookies.first(where: { $0.name == Pairing.deviceCookie }) else { throw PairError("The console accepted the passkey but sent no sign-in.") }
        return cookie.value
    }
}

func b64(_ data: Data) -> String {
    data.base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
}

func unb64(_ text: String) throws -> Data {
    var s = text.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
    while s.count % 4 != 0 { s += "=" }
    guard let data = Data(base64Encoded: s) else { throw PairError("The console sent a challenge this app cannot read.") }
    return data
}

// Attestation reads what the console's page gets from the browser and iOS
// gives only inside the attestation object: the authenticator data, and the
// credential's public key as a SubjectPublicKeyInfo (the browser's
// getPublicKey()). An iPhone's passkeys are ES256 (P-256) keys.
enum Attestation {
    static func read(_ object: Data) throws -> (authData: Data, spki: Data) {
        var cbor = CBOR(Array(object))
        guard case .map(let top) = try cbor.value(), case .bytes(let auth)? = top.first(where: { $0.0 == .text("authData") })?.1 else {
            throw PairError("The passkey's answer could not be read.")
        }
        // rpIdHash 32, flags 1, signCount 4, aaguid 16, credential id length 2.
        guard auth.count > 55 else { throw PairError("The passkey's answer could not be read.") }
        let idLength = Int(auth[53]) << 8 | Int(auth[54])
        let start = 55 + idLength
        guard auth.count > start else { throw PairError("The passkey's answer could not be read.") }
        var key = CBOR(Array(auth[start...]))
        guard case .map(let cose) = try key.value(),
              case .bytes(let x)? = cose.first(where: { $0.0 == .int(-2) })?.1,
              case .bytes(let y)? = cose.first(where: { $0.0 == .int(-3) })?.1,
              cose.contains(where: { $0.0 == .int(3) && $0.1 == .int(-7) }), x.count == 32, y.count == 32 else {
            throw PairError("This passkey's key is not one the console takes (ES256).")
        }
        // The DER prefix of a P-256 SubjectPublicKeyInfo, then the point.
        let prefix: [UInt8] = [0x30, 0x59, 0x30, 0x13, 0x06, 0x07, 0x2A, 0x86, 0x48, 0xCE, 0x3D, 0x02, 0x01, 0x06, 0x08, 0x2A, 0x86, 0x48, 0xCE, 0x3D, 0x03, 0x01, 0x07, 0x03, 0x42, 0x00, 0x04]
        return (Data(auth), Data(prefix + x + y))
    }
}

// CBOR reads the little of CBOR an attestation object uses: maps, byte and
// text strings, integers and arrays.
struct CBOR {
    indirect enum Value: Equatable {
        case int(Int)
        case bytes([UInt8])
        case text(String)
        case array([Value])
        case map([(Value, Value)])
        case other

        static func == (a: Value, b: Value) -> Bool {
            switch (a, b) {
            case (.int(let x), .int(let y)): return x == y
            case (.bytes(let x), .bytes(let y)): return x == y
            case (.text(let x), .text(let y)): return x == y
            default: return false
            }
        }
    }

    private let bytes: [UInt8]
    private var at = 0

    init(_ bytes: [UInt8]) { self.bytes = bytes }

    private mutating func take(_ n: Int) throws -> [UInt8] {
        guard n >= 0, at + n <= bytes.count else { throw PairError("The passkey's answer could not be read.") }
        defer { at += n }
        return Array(bytes[at..<at + n])
    }

    private mutating func length(_ info: UInt8) throws -> Int {
        switch info {
        case 0..<24: return Int(info)
        case 24: return Int(try take(1)[0])
        case 25: return try take(2).reduce(0) { $0 << 8 | Int($1) }
        case 26: return try take(4).reduce(0) { $0 << 8 | Int($1) }
        case 27: return try take(8).reduce(0) { $0 << 8 | Int($1) }
        default: throw PairError("The passkey's answer could not be read.")
        }
    }

    mutating func value() throws -> Value {
        let head = try take(1)[0]
        let major = head >> 5, info = head & 0x1F
        switch major {
        case 0: return .int(try length(info))
        case 1: return .int(-1 - (try length(info)))
        case 2: return .bytes(try take(try length(info)))
        case 3: return .text(String(decoding: try take(try length(info)), as: UTF8.self))
        case 4: return .array(try (0..<length(info)).map { _ in try value() })
        case 5: return .map(try (0..<length(info)).map { _ in (try value(), try value()) })
        default:
            if major == 7 { return .other }
            throw PairError("The passkey's answer could not be read.")
        }
    }
}
