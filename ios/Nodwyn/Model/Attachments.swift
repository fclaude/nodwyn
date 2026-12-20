import Foundation

// Attachment is a file chosen for the next message, as attach.js keeps one:
// held by the app until the message is sent, then uploaded to the bridge
// (POST /attach), which stages it and hands it to the daemon. The daemon
// extracts, redacts and records it; the app never reads the content. An
// image is not extracted: the daemon asks first whether it may go to the
// model as it is, and the upload waits for that answer, which arrives as an
// ordinary confirm in the conversation.
struct Attachment: Identifiable, Equatable {
    let id = UUID()
    var name: String
    var data: Data

    var isImage: Bool { Attachment.isImage(name) }

    // The bridge's limit for a file, and the daemon's for an image.
    static let maxBytes = 20 << 20
    static let maxImageBytes = 10 << 20

    static func isImage(_ name: String) -> Bool {
        name.range(of: #"\.(png|jpe?g|gif|webp)$"#, options: [.regularExpression, .caseInsensitive]) != nil
    }

    // refusal says why a file cannot be attached, or nil when it can.
    static func refusal(name: String, bytes: Int) -> String? {
        if bytes > maxBytes { return "\(name) is larger than 20 MB." }
        if isImage(name) && bytes > maxImageBytes { return "\(name) is larger than 10 MB, the most an image may be." }
        if bytes == 0 { return "\(name) is empty." }
        return nil
    }

    // request is the upload of this file to a task, signed as the
    // connection's socket is (the device's sign-in and the console's
    // Origin): POST /attach?id=SESSION&name=NAME with the file as the body.
    func request(host: Host, token: String, session: String) -> URLRequest {
        var components = URLComponents(url: host.origin, resolvingAgainstBaseURL: false)!
        components.path = "/attach"
        components.queryItems = [URLQueryItem(name: "id", value: session), URLQueryItem(name: "name", value: name)]
        // URLComponents leaves + as it is, which a server reads as a space.
        components.percentEncodedQuery = components.percentEncodedQuery?.replacingOccurrences(of: "+", with: "%2B")
        var request = URLRequest(url: components.url!)
        request.httpMethod = "POST"
        request.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        // An image's upload waits for its confirm, which the daemon gives up
        // on after ten minutes; the bridge waits twelve.
        request.timeoutInterval = Attachment.uploadWait
        Pairing.sign(&request, host: host, token: token)
        return request
    }

    static let uploadWait: TimeInterval = 12 * 60 + 30

    // receipt reads the bridge's answer: the daemon's receipt, or the
    // bridge's or the daemon's reason in plain text.
    static func receipt(name: String, status: Int, body: Data) throws -> JSON {
        let text = String(decoding: body, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        guard (200..<300).contains(status) else {
            throw Connection.CallError(message: "\(name): \(text.isEmpty ? HTTPURLResponse.localizedString(forStatusCode: status) : text)")
        }
        return JSON.parse(body) ?? .null
    }

    // uploads carries no cookies and no cache, as Pairing.session, and
    // waits as long as an image's confirm may.
    static let uploads: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.httpShouldSetCookies = false
        config.httpCookieAcceptPolicy = .never
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.timeoutIntervalForRequest = uploadWait
        config.timeoutIntervalForResource = uploadWait + 60
        return URLSession(configuration: config)
    }()
}
