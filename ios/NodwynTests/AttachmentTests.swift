import ImageIO
import UniformTypeIdentifiers
import XCTest
@testable import Nodwyn

// A file goes to the bridge as attach.js sends it (POST /attach, server.go):
// these check the request, the limits and the answer, and that a photo
// loses what it carries besides its pixels.
final class AttachmentTests: XCTestCase {
    func testWhatIsAnImage() {
        for name in ["a.png", "b.JPG", "c.jpeg", "d.gif", "e.webp"] { XCTAssertTrue(Attachment.isImage(name), name) }
        for name in ["a.heic", "notes.md", "png", "a.png.txt"] { XCTAssertFalse(Attachment.isImage(name), name) }
    }

    func testTheLimitsAreTheBridgesAndTheDaemons() {
        XCTAssertNil(Attachment.refusal(name: "a.md", bytes: 20 << 20))
        XCTAssertEqual(Attachment.refusal(name: "a.md", bytes: (20 << 20) + 1), "a.md is larger than 20 MB.")
        XCTAssertNil(Attachment.refusal(name: "a.png", bytes: 10 << 20))
        XCTAssertEqual(Attachment.refusal(name: "a.png", bytes: (10 << 20) + 1), "a.png is larger than 10 MB, the most an image may be.")
        XCTAssertEqual(Attachment.refusal(name: "a.md", bytes: 0), "a.md is empty.")
    }

    func testTheUploadIsSignedAsTheSocketIs() throws {
        let file = Attachment(name: "a b+c.png", data: Data([1, 2, 3]))
        let device = Host(id: "https://nodwyn.example.net", name: "phone", session: false)
        let request = file.request(host: device, token: "TOKEN", session: "20261220T055602Z-a34dc6e1")
        let url = try XCTUnwrap(request.url)
        XCTAssertEqual(url.path, "/attach")
        let query = try XCTUnwrap(URLComponents(url: url, resolvingAgainstBaseURL: false)?.percentEncodedQuery)
        // A + in a name is encoded, or the bridge reads it as a space.
        XCTAssertEqual(query, "id=20261220T055602Z-a34dc6e1&name=a%20b%2Bc.png")
        XCTAssertEqual(request.httpMethod, "POST")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Origin"), "https://nodwyn.example.net")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Cookie"), "nodwyn_device=TOKEN")
        XCTAssertNil(request.value(forHTTPHeaderField: "Authorization"))
        XCTAssertEqual(request.value(forHTTPHeaderField: "Content-Type"), "application/octet-stream")
        // An image's upload waits for its confirm: longer than the
        // bridge's twelve minutes.
        XCTAssertGreaterThan(request.timeoutInterval, 12 * 60)

        // A simulator paired with a loopback console's code sends the run's
        // session instead.
        let loopback = Host(id: "http://127.0.0.1:7811", name: "", session: true)
        let local = file.request(host: loopback, token: "SESSION", session: "S")
        XCTAssertEqual(local.value(forHTTPHeaderField: "Authorization"), "Bearer SESSION")
        XCTAssertNil(local.value(forHTTPHeaderField: "Cookie"))
        XCTAssertEqual(local.value(forHTTPHeaderField: "Origin"), "http://127.0.0.1:7811")
    }

    func testTheAnswerIsTheReceiptOrTheReason() throws {
        let receipt = try Attachment.receipt(name: "a.png", status: 200, body: Data(#"{"id":"f2dvqijbk7","name":"a.png"}"#.utf8))
        XCTAssertEqual(receipt["id"], "f2dvqijbk7")
        XCTAssertThrowsError(try Attachment.receipt(name: "a.png", status: 422, body: Data("the image was not allowed\n".utf8))) { error in
            XCTAssertEqual(error.localizedDescription, "a.png: the image was not allowed")
        }
        XCTAssertThrowsError(try Attachment.receipt(name: "a.png", status: 403, body: Data())) { error in
            XCTAssertTrue(error.localizedDescription.hasPrefix("a.png: "), error.localizedDescription)
            XCTAssertGreaterThan(error.localizedDescription.count, "a.png: ".count)
        }
    }

    // photo makes an image of the given type that says where it was taken.
    private func photo(_ type: UTType) throws -> Data {
        let context = try XCTUnwrap(CGContext(data: nil, width: 64, height: 48, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.setFillColor(red: 0.2, green: 0.4, blue: 0.8, alpha: 1)
        context.fill(CGRect(x: 0, y: 0, width: 64, height: 48))
        let image = try XCTUnwrap(context.makeImage())
        let out = NSMutableData()
        let destination = try XCTUnwrap(CGImageDestinationCreateWithData(out, type.identifier as CFString, 1, nil))
        let gps: [CFString: Any] = [kCGImagePropertyGPSLatitude: 64.1466, kCGImagePropertyGPSLatitudeRef: "N", kCGImagePropertyGPSLongitude: 21.9426, kCGImagePropertyGPSLongitudeRef: "W"]
        CGImageDestinationAddImage(destination, image, [kCGImagePropertyGPSDictionary: gps] as CFDictionary)
        XCTAssertTrue(CGImageDestinationFinalize(destination))
        return out as Data
    }

    private func properties(_ data: Data) throws -> [CFString: Any] {
        let source = try XCTUnwrap(CGImageSourceCreateWithData(data as CFData, nil))
        return try XCTUnwrap(CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any])
    }

    func testAPhotoGoesWithoutWhereItWasTaken() throws {
        for (type, ext) in [(UTType.jpeg, "jpg"), (.png, "png"), (.heic, "jpg")] {
            let original = try photo(type)
            if type != .heic {
                // The check would see the location if it were kept.
                XCTAssertNotNil(try properties(original)[kCGImagePropertyGPSDictionary], "\(type)")
            }
            let made = try XCTUnwrap(PhotoFile.encode(original, type: type, base: "photo"))
            XCTAssertEqual(made.name, "photo.\(ext)")
            XCTAssertTrue(Attachment.isImage(made.name))
            let kept = try properties(made.data)
            XCTAssertNil(kept[kCGImagePropertyGPSDictionary], "\(type) kept its location")
            XCTAssertEqual(kept[kCGImagePropertyPixelWidth] as? Int, 64)
        }
    }

    func testAGIFGoesAsItIs() throws {
        let gif = try photo(.gif)
        let made = try XCTUnwrap(PhotoFile.encode(gif, type: .gif, base: "photo"))
        XCTAssertEqual(made.name, "photo.gif")
        XCTAssertEqual(made.data, gif)
    }
}
