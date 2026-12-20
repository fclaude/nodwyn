import SwiftUI

// Which folds the person opened, kept by node so a redraw keeps them open.
@MainActor
@Observable
final class Folds {
    var open: Set<UUID> = []
    var closed: Set<UUID> = [] // folds the transcript opened (a failure) that the person closed
    func isOpen(_ n: TNode) -> Bool { open.contains(n.id) || (n.open && !closed.contains(n.id)) }
    func toggle(_ n: TNode) {
        if isOpen(n) {
            open.remove(n.id)
            closed.insert(n.id)
        } else {
            open.insert(n.id)
            closed.remove(n.id)
        }
    }
}

// TurnView draws one top-level node of the transcript.
struct TurnView: View {
    let node: TNode
    // version changes whenever the transcript changed a node in place, so a
    // row whose node is the same object draws again.
    let version: Int
    // undo puts the folder back as it was before a message whose workspace
    // was kept (ADR 65); nil where nobody can act from the transcript.
    var undo: ((Int) -> Void)? = nil
    var canUndo = true
    @Environment(Folds.self) private var folds
    @State private var askingUndo = false

    var body: some View {
        switch node.kind {
        case .user, .attached:
            VStack(alignment: .leading, spacing: 6) {
                Text(node.label).font(Face.sans(13, .semibold)).foregroundStyle(Ink.faint)
                if !node.text.isEmpty {
                    Text(node.text).font(Face.sans(16)).foregroundStyle(Ink.ink).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                ForEach(node.children) { chip in AttachmentChip(node: chip) }
                if let undo, node.turn > 0 {
                    // Two steps, as the console's Undo this turn and Delete.
                    Button("Undo this turn") { askingUndo = true }
                        .buttonStyle(PillButton(kind: .ghost))
                        .disabled(!canUndo)
                        .confirmationDialog("Put the folder back as it was before this message? Files changed since are written back and files added since are removed; what git ignores is left alone.", isPresented: $askingUndo, titleVisibility: .visible) {
                            Button("Undo", role: .destructive) { undo(node.turn) }
                        }
                }
            }
            .padding(14)
            .background(Ink.surface2, in: RoundedRectangle(cornerRadius: 14))
        case .agent:
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 6) {
                    Circle().fill(Ink.accent).frame(width: 7, height: 7)
                    Text("nodwyn").font(Face.sans(13, .semibold)).foregroundStyle(Ink.faint)
                }
                ForEach(node.children) { child in NodeView(node: child, version: version) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        case .marker:
            Text(node.label).font(Face.sans(13)).foregroundStyle(node.cls == "warn" ? Ink.warnInk : Ink.faint)
                .frame(maxWidth: .infinity, alignment: .center).padding(.vertical, 4)
        default:
            NodeView(node: node, version: version)
        }
    }
}

struct AttachmentChip: View {
    let node: TNode
    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: "paperclip").font(.system(size: 12))
            Text(node.label).font(Face.sans(13, .medium))
            if !node.what.isEmpty { Text(node.what).font(Face.sans(12)).foregroundStyle(Ink.faint) }
        }
        .padding(.horizontal, 10).padding(.vertical, 5)
        .background(Ink.surface, in: Capsule())
    }
}

// NodeView draws a node inside a turn, and its children when it folds.
struct NodeView: View {
    let node: TNode
    let version: Int
    @Environment(Folds.self) private var folds

    var body: some View {
        switch node.kind {
        case .prose:
            MarkdownView(blocks: node.blocks).textSelection(.enabled)
        case .streaming:
            Text(node.text).font(Face.sans(16)).foregroundStyle(Ink.ink2).frame(maxWidth: .infinity, alignment: .leading)
        case .thinking:
            disclosure(label: node.label, what: node.what, tint: Ink.faint) {
                Text(node.text).font(Face.mono(13)).foregroundStyle(Ink.muted).textSelection(.enabled)
            }
        case .activity:
            disclosure(label: node.label, what: node.what, failed: node.failedCount, framed: true) {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(node.children) { child in NodeView(node: child, version: version) }
                }
            }
        case .group:
            disclosure(label: node.label, what: node.what, icon: node.icon, extra: node.names) {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(node.children) { child in NodeView(node: child, version: version) }
                }
            }
        case .call:
            disclosure(label: node.label, what: node.mono, mono: true, result: node.result, resultCls: node.cls) {
                Text(node.detail.trimmingCharacters(in: .whitespacesAndNewlines)).font(Face.mono(12)).foregroundStyle(Ink.muted).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        case .step:
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Image(systemName: node.icon == "doc" ? "doc" : node.icon == "plug" ? "powerplug" : "terminal").font(.system(size: 12)).foregroundStyle(Ink.faint)
                    if !node.label.isEmpty { Text(node.label).font(Face.sans(14, .medium)).foregroundStyle(Ink.ink2) }
                    Text(node.mono).font(Face.mono(13)).foregroundStyle(Ink.ink2).lineLimit(2)
                    if !node.names.isEmpty { Text(node.names).font(Face.mono(12)).foregroundStyle(Ink.faint).lineLimit(1) }
                    Spacer(minLength: 4)
                    Text(node.result).font(Face.sans(12, .medium)).foregroundStyle(node.cls == "failed" ? Ink.bad : node.cls == "ok" ? Ink.ok : Ink.faint)
                }
                if !node.note.isEmpty { Text(node.note).font(Face.sans(12)).foregroundStyle(Ink.faint) }
                disclosure(label: "Details", what: "", small: true) {
                    Text(node.detail.trimmingCharacters(in: .whitespacesAndNewlines)).font(Face.mono(12)).foregroundStyle(Ink.muted).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        case .audit:
            let color: Color = node.cls == "bad" ? Ink.bad : node.cls == "warn" ? Ink.warnInk : Ink.muted
            if node.detail.isEmpty {
                Text(node.label).font(Face.sans(14)).foregroundStyle(color).frame(maxWidth: .infinity, alignment: .leading)
            } else {
                disclosure(label: node.label, what: "", tint: color, plain: true) {
                    Text(node.detail).font(Face.mono(12)).foregroundStyle(Ink.muted).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        case .usage:
            Text(node.text).font(Face.sans(12)).foregroundStyle(Ink.faint)
        default:
            Text(node.label).font(Face.sans(14)).foregroundStyle(Ink.muted)
        }
    }

    // disclosure is a row that opens to what it folds, the console's
    // <details>.
    @ViewBuilder
    private func disclosure<Body: View>(label: String, what: String, icon: String = "", extra: String = "", failed: String = "", mono: Bool = false, result: String = "", resultCls: String = "", tint: Color = Ink.ink2, framed: Bool = false, small: Bool = false, plain: Bool = false, @ViewBuilder content: () -> Body) -> some View {
        let open = folds.isOpen(node) || (small && folds.open.contains(detailID))
        VStack(alignment: .leading, spacing: 8) {
            Button {
                withAnimation(.easeOut(duration: 0.15)) {
                    if small {
                        if folds.open.contains(detailID) { folds.open.remove(detailID) } else { folds.open.insert(detailID) }
                    } else { folds.toggle(node) }
                }
            } label: {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Image(systemName: "chevron.right").font(.system(size: small ? 9 : 11, weight: .semibold)).rotationEffect(.degrees(open ? 90 : 0)).foregroundStyle(Ink.faint)
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text(label).font(mono ? Face.mono(13) : Face.sans(small ? 12 : 14, plain ? .regular : .medium)).foregroundStyle(tint).lineLimit(mono ? 1 : nil)
                            if !failed.isEmpty { Text(failed).font(Face.sans(12, .semibold)).foregroundStyle(Ink.bad) }
                        }
                        if !what.isEmpty { Text(what).font(mono ? Face.mono(12) : Face.sans(13)).foregroundStyle(Ink.faint).lineLimit(mono ? 1 : 3) }
                        if !extra.isEmpty { Text(extra).font(Face.mono(11)).foregroundStyle(Ink.ghost).lineLimit(1) }
                    }
                    Spacer(minLength: 4)
                    if !result.isEmpty { Text(result).font(Face.sans(12, .medium)).foregroundStyle(resultCls == "failed" ? Ink.bad : resultCls == "ok" ? Ink.ok : Ink.faint) }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if open {
                content().padding(.leading, small ? 12 : 16)
            }
        }
        .padding(framed ? 10 : 0)
        .background(framed ? Ink.aside : .clear, in: RoundedRectangle(cornerRadius: 10))
    }

    private var detailID: UUID {
        // A step's Details fold is its own: derived from the step's id so it
        // survives a redraw.
        var bytes = node.id.uuid
        bytes.15 ^= 0x5A
        return UUID(uuid: bytes)
    }
}
