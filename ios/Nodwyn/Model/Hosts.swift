import Foundation
import Security

// A host is a nodwyn console this phone has paired with: its origin, what
// the person called it, and how it signs in. A device's sign-in is the token
// the console set as its cookie on pairing (browser.md, "Other devices"); a
// console on this computer's loopback address hands its page the run's
// session instead (ADR 30, amended 2026-10-19), which only a simulator on
// the same Mac ever reaches. Either is a credential, so it lives in the
// keychain, never in the defaults beside the list.
struct Host: Codable, Identifiable, Hashable {
    var id: String // the origin, scheme://host[:port]
    var name: String // the device name it paired as
    var session: Bool // the sign-in is a loopback session token, not a device cookie

    var origin: URL { URL(string: id)! }
    var secure: Bool { origin.scheme == "https" }
    var label: String { origin.host(percentEncoded: false).map { h in origin.port.map { "\(h):\($0)" } ?? h } ?? id }
}

enum Keychain {
    static let service = "nodwyn.host"

    @discardableResult
    static func save(_ value: String, for account: String) -> Bool {
        let query: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account]
        SecItemDelete(query as CFDictionary)
        var add = query
        add[kSecValueData as String] = Data(value.utf8)
        // The sign-in is the device's alone: it is neither synced nor
        // restored onto another phone, which would then be this device.
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        return SecItemAdd(add as CFDictionary, nil) == errSecSuccess
    }

    static func read(_ account: String) -> String? {
        let query: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account, kSecReturnData as String: true, kSecMatchLimit as String: kSecMatchLimitOne]
        var out: AnyObject?
        guard SecItemCopyMatching(query as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    static func remove(_ account: String) {
        let query: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account]
        SecItemDelete(query as CFDictionary)
    }
}

@MainActor
@Observable
final class HostList {
    private(set) var hosts: [Host] = []
    var current: Host?

    private let key = "nodwyn.hosts"
    private let currentKey = "nodwyn.current"

    init() {
        if let data = UserDefaults.standard.data(forKey: key), let list = try? JSONDecoder().decode([Host].self, from: data) {
            // A host whose sign-in is gone (a restored backup carries the
            // list but not this device's keychain item) pairs again.
            hosts = list.filter { Keychain.read($0.id) != nil }
        }
        let last = UserDefaults.standard.string(forKey: currentKey)
        current = hosts.first { $0.id == last } ?? hosts.first
    }

    func token(_ host: Host) -> String? { Keychain.read(host.id) }

    func add(_ host: Host, token: String) throws {
        guard Keychain.save(token, for: host.id) else { throw PairError("Paired, but this phone's keychain did not keep the sign-in: pair again.") }
        hosts.removeAll { $0.id == host.id }
        hosts.append(host)
        choose(host)
        persist()
    }

    func choose(_ host: Host?) {
        current = host
        UserDefaults.standard.set(host?.id, forKey: currentKey)
    }

    // forget drops a host and its sign-in from this phone. The console still
    // lists the device until it is revoked there (Settings › Keys & devices
    // or `nodwyn devices revoke`), which the app says when it does this.
    func forget(_ host: Host) {
        Keychain.remove(host.id)
        hosts.removeAll { $0.id == host.id }
        if current?.id == host.id { choose(hosts.first) }
        persist()
    }

    private func persist() {
        UserDefaults.standard.set(try? JSONEncoder().encode(hosts), forKey: key)
    }
}

// Pairing talks to the console's /pair endpoint as its own pairing page does
// (connection.js, pair): a same-origin JSON POST. The app sends the Origin
// the console expects for the address it was given, since the console
// refuses any other (server.go, ServeHTTP).
enum Pairing {
    struct Info { var shared: Bool; var passkey: Bool; var passkeys: Bool }

    // normalise turns what the person typed or pasted into an origin and an
    // invitation, if the paste was an invitation link (`/#invite=CODE`).
    static func normalise(_ text: String) -> (origin: URL, invite: String)? {
        var s = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.isEmpty { return nil }
        if !s.contains("://") { s = "https://" + s }
        guard let url = URL(string: s), let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https", let host = url.host(percentEncoded: false), !host.isEmpty else { return nil }
        var invite = ""
        if let fragment = url.fragment, let range = fragment.range(of: #"(?:^|&)invite=([A-Za-z0-9-]+)"#, options: .regularExpression) {
            invite = String(fragment[range]).replacingOccurrences(of: "&", with: "").replacingOccurrences(of: "invite=", with: "")
        }
        var c = URLComponents()
        c.scheme = scheme
        c.host = host
        c.port = url.port
        guard let origin = c.url else { return nil }
        return (origin, invite)
    }

    static func originString(_ origin: URL) -> String {
        var s = "\(origin.scheme!)://\(origin.host(percentEncoded: false)!)"
        if let port = origin.port { s += ":\(port)" }
        return s
    }

    static func info(_ origin: URL) async throws -> Info {
        var request = URLRequest(url: origin.appending(path: "pair"))
        request.setValue(originString(origin), forHTTPHeaderField: "Origin")
        request.cachePolicy = .reloadIgnoringLocalCacheData
        let (data, response) = try await session.data(for: request)
        guard (response as? HTTPURLResponse)?.statusCode == 200, let json = JSON.parse(data) else {
            throw PairError("\(originString(origin)) did not answer as a nodwyn console.")
        }
        return Info(shared: json["shared"].bool, passkey: json["passkey"].bool, passkeys: json["passkeys"].bool)
    }

    // pair exchanges an invitation (and the device's name) or a pairing code
    // for a sign-in, returning the token and whether it is a session.
    static func pair(_ origin: URL, invite: String, device: String, code: String) async throws -> (token: String, session: Bool) {
        var request = URLRequest(url: origin.appending(path: "pair"))
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue(originString(origin), forHTTPHeaderField: "Origin")
        let body: JSON = invite.isEmpty ? ["code": .string(code)] : ["invite": .string(invite), "device": .string(device)]
        request.httpBody = body.data()
        let (data, response) = try await session.data(for: request)
        guard let http = response as? HTTPURLResponse else { throw PairError("Pairing failed.") }
        if !(200..<300).contains(http.statusCode) {
            let text = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
            throw PairError(text.isEmpty ? "Pairing failed (\(http.statusCode))." : text)
        }
        if http.statusCode == 200, let token = JSON.parse(data)?["session"].string, !token.isEmpty {
            return (token, true)
        }
        // The device's token comes as its cookie, which this app keeps
        // itself rather than in a shared cookie jar.
        let cookies = HTTPCookie.cookies(withResponseHeaderFields: http.allHeaderFields as? [String: String] ?? [:], for: origin)
        guard let cookie = cookies.first(where: { $0.name == deviceCookie }) else { throw PairError("The console paired this device but sent no sign-in.") }
        return (cookie.value, false)
    }

    // paired asks whether the console takes this sign-in: true or false, or
    // nil when it cannot be reached.
    static func paired(_ host: Host, token: String) async -> Bool? {
        var request = URLRequest(url: host.origin.appending(path: "paired"))
        sign(&request, host: host, token: token)
        guard let (data, response) = try? await session.data(for: request), let http = response as? HTTPURLResponse else { return nil }
        if http.statusCode >= 500 { return nil }
        return http.statusCode == 200 && JSON.parse(data)?["paired"].bool == true
    }

    static func sign(_ request: inout URLRequest, host: Host, token: String) {
        request.setValue(originString(host.origin), forHTTPHeaderField: "Origin")
        if host.session { request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") } else { request.setValue("\(deviceCookie)=\(token)", forHTTPHeaderField: "Cookie") }
    }

    static let deviceCookie = "nodwyn_device"

    // session keeps no cookies and no cache: the token is sent by hand, and
    // the console's answers are no-store anyway.
    static let session: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.httpShouldSetCookies = false
        config.httpCookieAcceptPolicy = .never
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.timeoutIntervalForRequest = 15
        return URLSession(configuration: config)
    }()
}

struct PairError: LocalizedError {
    var message: String
    init(_ message: String) { self.message = message }
    var errorDescription: String? { message }
}
