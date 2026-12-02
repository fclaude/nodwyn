import SwiftUI
import UIKit

// The console's design tokens (style.css), each written once as its light
// and dark value, so the app looks like the console it replaces in either
// appearance.
extension Color {
    init(light: UInt32, dark: UInt32, alpha: CGFloat = 1) {
        self.init(uiColor: UIColor { traits in
            let v = traits.userInterfaceStyle == .dark ? dark : light
            return UIColor(red: CGFloat((v >> 16) & 0xFF) / 255, green: CGFloat((v >> 8) & 0xFF) / 255, blue: CGFloat(v & 0xFF) / 255, alpha: alpha)
        })
    }
}

enum Ink {
    static let bg = Color(light: 0xF5F2EA, dark: 0x171613)
    static let sidebar = Color(light: 0xEFEBE2, dark: 0x1D1B18)
    static let aside = Color(light: 0xF0EDE5, dark: 0x1B1A17)
    static let surface = Color(light: 0xFCFBF8, dark: 0x22201C)
    static let surface2 = Color(light: 0xECE8DE, dark: 0x2A2823)
    static let line = Color(light: 0xDDD7CA, dark: 0x34312B)
    static let lineStrong = Color(light: 0xCFC8B8, dark: 0x45413A)
    static let lineInput = Color(light: 0xD6D0C2, dark: 0x3D3A33)
    static let ink = Color(light: 0x1C1B18, dark: 0xECE7DC)
    static let ink2 = Color(light: 0x3A3731, dark: 0xD6D0C3)
    static let muted = Color(light: 0x57534A, dark: 0xB5AE9F)
    static let faint = Color(light: 0x6E695E, dark: 0x958E80)
    static let ghost = Color(light: 0xB5AE9F, dark: 0x5A554C)
    static let invertBg = Color(light: 0x1C1B18, dark: 0xECE7DC)
    static let invertFg = Color(light: 0xF5F2EA, dark: 0x171613)
    static let accent = Color(light: 0x2F4FC4, dark: 0x4B68D9)
    static let accentLink = Color(light: 0x2F4FC4, dark: 0x9DB0F5)
    static let ok = Color(light: 0x1D6B37, dark: 0x7BC48E)
    static let okDot = Color(light: 0x2E7D4F, dark: 0x5FB27A)
    static let bad = Color(light: 0x9A2E1F, dark: 0xF08A7A)
    static let warnBg = Color(light: 0xFFF8EE, dark: 0x2A1F15)
    static let warnLine = Color(light: 0xE8C39B, dark: 0x6B4420)
    static let warnLineStrong = Color(light: 0xE0A56B, dark: 0x9A5E28)
    static let warnChip = Color(light: 0xF6E1C8, dark: 0x4A2F16)
    static let warnInk = Color(light: 0x7A3606, dark: 0xF5C08E)
    static let warnDot = Color(light: 0xC2570C, dark: 0xE08A3C)
    static let codeBg = Color(light: 0xFFFDF9, dark: 0x1E1C19)
    static let addBg = Color(light: 0xE3EFDF, dark: 0x1C3322)
    static let addInk = Color(light: 0x173F24, dark: 0xB5E0BE)
    static let delBg = Color(light: 0xF6E1DC, dark: 0x3A1F1B)
    static let delInk = Color(light: 0x6B1F14, dark: 0xF2B8AE)
}

// The console's three typefaces: Newsreader for headings, Instrument Sans
// for the rest, and Nodwyn Console Mono (a subset of IBM Plex Mono) for
// code, falling back to the system's where a glyph is missing.
enum Face {
    static func serif(_ size: CGFloat, _ weight: Font.Weight = .regular) -> Font { .custom("Newsreader16pt-Regular", size: size).weight(weight) }
    static func sans(_ size: CGFloat, _ weight: Font.Weight = .regular, relativeTo style: Font.TextStyle = .body) -> Font { .custom("InstrumentSans-Regular", size: size, relativeTo: style).weight(weight) }
    static func mono(_ size: CGFloat, _ weight: Font.Weight = .regular) -> Font { .custom(weight == .regular ? "NodwynConsoleMono-Regular" : "NodwynConsoleMono-Medium", size: size, relativeTo: .body) }
}

// The logo: "nodwyn" in the serif with the accent's full stop.
struct Logo: View {
    var size: CGFloat = 26
    var body: some View {
        (Text("nodwyn").font(Face.serif(size, .semibold)).foregroundColor(Ink.ink) + Text(".").font(Face.serif(size, .semibold)).foregroundColor(Ink.accent))
            .accessibilityLabel("nodwyn")
    }
}

// Eyebrow is the small spaced capitals that head a section: NEEDS YOU.
struct Eyebrow: View {
    var text: String
    var color: Color = Ink.faint
    init(_ text: String, color: Color = Ink.faint) { self.text = text; self.color = color }
    var body: some View {
        Text(text.uppercased()).font(Face.sans(12, .semibold)).tracking(1.2).foregroundStyle(color)
    }
}

// Button styles the console's .btn classes have.
struct PillButton: ButtonStyle {
    enum Kind { case plain, accent, invert, danger, ghost }
    var kind: Kind = .plain
    var big = false

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(Face.sans(big ? 17 : 15, .medium))
            .padding(.horizontal, big ? 18 : 14)
            .padding(.vertical, big ? 14 : 8)
            .frame(maxWidth: big ? .infinity : nil)
            .foregroundStyle(foreground)
            .background(background, in: RoundedRectangle(cornerRadius: big ? 10 : 9))
            .overlay(RoundedRectangle(cornerRadius: big ? 10 : 9).strokeBorder(border, lineWidth: 1))
            .opacity(configuration.isPressed ? 0.75 : 1)
    }

    private var foreground: Color {
        switch kind {
        case .accent: return .white
        case .invert: return Ink.invertFg
        case .danger: return Ink.bad
        default: return Ink.ink
        }
    }

    private var background: Color {
        switch kind {
        case .accent: return Ink.accent
        case .invert: return Ink.invertBg
        case .plain: return Ink.surface
        default: return .clear
        }
    }

    private var border: Color {
        switch kind {
        case .plain: return Ink.lineStrong
        default: return .clear
        }
    }
}

// Tag is the small rounded label beside a card's title: a tool's name.
struct Tag: View {
    var text: String
    var mono = true
    var body: some View {
        Text(text)
            .font(mono ? Face.mono(13) : Face.sans(13, .semibold))
            .foregroundStyle(Ink.warnInk)
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(Ink.warnChip, in: RoundedRectangle(cornerRadius: 6))
    }
}

struct Card<Content: View>: View {
    var warn = false
    @ViewBuilder var content: Content
    var body: some View {
        VStack(alignment: .leading, spacing: 10) { content }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(warn ? Ink.warnBg : Ink.surface, in: RoundedRectangle(cornerRadius: 14))
            .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(warn ? Ink.warnLineStrong : Ink.line, lineWidth: 1))
    }
}

// Banner says something that stays until dismissed: an error, a notice.
struct Banner: View {
    var text: String
    var bad = false
    var dismiss: () -> Void
    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: bad ? "exclamationmark.triangle" : "info.circle").foregroundStyle(bad ? Ink.bad : Ink.muted)
            Text(text).font(Face.sans(14)).foregroundStyle(Ink.ink2).frame(maxWidth: .infinity, alignment: .leading)
            Button(action: dismiss) { Image(systemName: "xmark").font(.system(size: 13, weight: .semibold)) }.foregroundStyle(Ink.faint).accessibilityLabel("Dismiss")
        }
        .padding(12)
        .background(bad ? Ink.delBg : Ink.surface2, in: RoundedRectangle(cornerRadius: 10))
    }
}
