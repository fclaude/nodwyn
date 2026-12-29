import XCTest
import Network
@testable import Nodwyn

// Fixtures reads what the test bundle carries: session logs the demo daemon
// wrote (`go run ./test/browser/demo -seed`, then a task driven from the
// app), and the protocol's schema as the Go side generates it.
enum Fixtures {
    private final class Marker {}
    static let bundle = Bundle(for: Marker.self)

    // log reads a session log, one record a line, as log.read returns them.
    static func log(_ name: String, file: StaticString = #filePath, line: UInt = #line) throws -> [JSON] {
        let url = try XCTUnwrap(bundle.url(forResource: name, withExtension: "jsonl", subdirectory: "Fixtures"), "no fixture \(name)", file: file, line: line)
        let text = try String(contentsOf: url, encoding: .utf8)
        return try text.split(separator: "\n").map { try XCTUnwrap(JSON.parse(Data($0.utf8)), "a line of \(name) is not JSON", file: file, line: line) }
    }

    static func schema(file: StaticString = #filePath, line: UInt = #line) throws -> Schema {
        let url = try XCTUnwrap(bundle.url(forResource: "protocol.schema", withExtension: "json"), "the schema is not in the bundle", file: file, line: line)
        return Schema(try XCTUnwrap(JSON.parse(try Data(contentsOf: url)), file: file, line: line))
    }
}

// Schema checks a value against a definition of docs/protocol.schema.json,
// for the parts of JSON Schema that file uses on requests: $ref, allOf,
// type, const, properties, required, items, minimum, and
// unevaluatedProperties false. It is a test's check that the app sends what
// the daemon's contract says, not a validator for any schema.
struct Schema {
    let root: JSON

    init(_ root: JSON) { self.root = root }

    func def(_ name: String) -> JSON { root["$defs"][name] }

    // problems lists where value breaks the definition named, empty when it
    // keeps to it.
    func problems(_ value: JSON, against name: String) -> [String] {
        var out: [String] = []
        check(value, def(name), at: name, into: &out)
        return out
    }

    private func resolve(_ s: JSON) -> JSON {
        let ref = s["$ref"].str
        guard ref.hasPrefix("#/$defs/") else { return s }
        return resolve(def(String(ref.dropFirst("#/$defs/".count))))
    }

    // known is every property a schema and its allOf name, which
    // unevaluatedProperties false allows.
    private func known(_ s: JSON) -> Set<String> {
        let s = resolve(s)
        var keys = Set(s["properties"].object.keys)
        for part in s["allOf"].array { keys.formUnion(known(part)) }
        return keys
    }

    private func check(_ value: JSON, _ raw: JSON, at path: String, into out: inout [String]) {
        let s = resolve(raw)
        if s.isNull { out.append("\(path): no such definition"); return }
        for part in s["allOf"].array { check(value, part, at: path, into: &out) }
        if !s["const"].isNull, s["const"] != value { out.append("\(path): \(value.compact) is not \(s["const"].compact)") }
        let types: [String] = s["type"].array.isEmpty ? (s["type"].string.map { [$0] } ?? []) : s["type"].array.map(\.str)
        if !types.isEmpty, !types.contains(where: { matches(value, $0) }) { out.append("\(path): \(value.compact) is not \(types.joined(separator: " or "))") }
        if let least = s["minimum"].double, let n = value.double, case .number = value, n < least { out.append("\(path): \(n) is below \(least)") }
        if case .object(let o) = value {
            for key in s["required"].array.map(\.str) where o[key] == nil { out.append("\(path): \(key) is missing") }
            for (key, sub) in s["properties"].object { if let v = o[key] { check(v, sub, at: "\(path).\(key)", into: &out) } }
            if s["unevaluatedProperties"] == .bool(false) {
                let allowed = known(s)
                for key in o.keys where !allowed.contains(key) { out.append("\(path): \(key) is not in the contract") }
            }
        }
        if case .array(let a) = value, !s["items"].isNull {
            for (i, v) in a.enumerated() { check(v, s["items"], at: "\(path)[\(i)]", into: &out) }
        }
    }

    private func matches(_ value: JSON, _ type: String) -> Bool {
        switch (type, value) {
        case ("null", .null), ("boolean", .bool), ("string", .string), ("array", .array), ("object", .object), ("number", .number): return true
        case ("integer", .number(let n)): return n == n.rounded()
        default: return false
        }
    }
}

// outline writes a transcript's tree as lines, a node's kind and label with
// its children indented, so a test reads what a person would see in order.
@MainActor
func outline(_ nodes: [TNode], depth: Int = 0) -> [String] {
    nodes.flatMap { n -> [String] in
        let words = [n.label, n.what, n.text].filter { !$0.isEmpty }.joined(separator: " | ")
        let line = String(repeating: "  ", count: depth) + "\(n.kind) \(words)" + (n.cls.isEmpty ? "" : " [\(n.cls)]")
        return [line] + outline(n.children, depth: depth + 1)
    }
}

// event makes a live notification's params as session.event carries them.
func event(_ kind: String, _ payload: JSON, seq: Int? = nil) -> JSON {
    var o: [String: JSON] = ["kind": .string(kind), "payload": payload, "id": "S1"]
    if let seq { o["seq"] = .number(Double(seq)) }
    return .object(o)
}


// until polls on the main actor, as the app and its tests do.
@MainActor
func until(_ what: String, _ holds: @MainActor () -> Bool) async throws {
    for _ in 0..<500 {
        if holds() { return }
        try await Task.sleep(for: .milliseconds(10))
    }
    XCTFail("it never came to this: \(what)")
    throw CancellationError()
}

// Bridge is a console's socket on this machine that answers each request
// with the frames a test gives, in their order.
@MainActor
final class Bridge {
    typealias Reply = @MainActor (JSON) -> JSON
    private let listener: NWListener
    private let answer: @MainActor (String, Reply) -> [JSON]
    private var sockets: [NWConnection] = []
    var port: UInt16 { listener.port?.rawValue ?? 0 }

    init(_ answer: @escaping @MainActor (String, Reply) -> [JSON]) async throws {
        self.answer = answer
        let socket = NWProtocolWebSocket.Options()
        socket.setClientRequestHandler(.main) { _, _ in
            NWProtocolWebSocket.Response(status: .accept, subprotocol: "nodwyn")
        }
        let parameters = NWParameters.tcp
        parameters.requiredInterfaceType = .loopback
        parameters.defaultProtocolStack.applicationProtocols.insert(socket, at: 0)
        listener = try NWListener(using: parameters)
        listener.newConnectionHandler = { [weak self] connection in
            MainActor.assumeIsolated {
                self?.sockets.append(connection)
                connection.start(queue: .main)
                self?.receive(connection)
            }
        }
        listener.start(queue: .main)
        for _ in 0..<500 where port == 0 { try await Task.sleep(for: .milliseconds(10)) }
        guard port != 0 else { throw CancellationError() }
    }

    func stop() {
        for s in sockets { s.cancel() }
        listener.cancel()
    }

    private func receive(_ connection: NWConnection) {
        connection.receiveMessage { [weak self] data, _, _, error in
            MainActor.assumeIsolated {
                guard let self, error == nil, let data, let request = JSON.parse(data) else { return }
                for frame in self.answer(request["method"].str, { ["jsonrpc": "2.0", "id": request["id"], "result": $0] }) {
                    let text = NWConnection.ContentContext(identifier: "text", metadata: [NWProtocolWebSocket.Metadata(opcode: .text)])
                    connection.send(content: frame.data(), contentContext: text, completion: .idempotent)
                }
                self.receive(connection)
            }
        }
    }
}
