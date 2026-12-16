import SwiftUI
import UIKit

/// Native mirror of the Web --ds-* design variables (frontend-ui-spec.md).
/// Views must consume these tokens; no glassmorphism, gradients or 3D effects.
enum DS {
    static let space1: CGFloat = 4
    static let space2: CGFloat = 8
    static let space3: CGFloat = 12
    static let space4: CGFloat = 16
    static let space6: CGFloat = 24
    static let space8: CGFloat = 32
    static let space10: CGFloat = 40
    static let space12: CGFloat = 48

    static let radius1: CGFloat = 4
    static let radius2: CGFloat = 8
    static let radius3: CGFloat = 12
    static let radius4: CGFloat = 16

    static let borderWidth: CGFloat = 1
    static let touchTarget: CGFloat = 44

    static let fontCaption: CGFloat = 12
    static let fontBody: CGFloat = 14
    static let fontSubtitle: CGFloat = 16
    static let fontTitle: CGFloat = 20
    static let fontDisplay: CGFloat = 32

    enum Colors {
        static let bgBase = dynamic(light: 0xF6F7F9, dark: 0x121418)
        static let surface = dynamic(light: 0xFFFFFF, dark: 0x1B1E24)
        static let surfaceSubtle = dynamic(light: 0xF9FAFB, dark: 0x252931)
        static let textPrimary = dynamic(light: 0x171A1F, dark: 0xE6E8EC)
        static let textSecondary = dynamic(light: 0x5F6672, dark: 0xAEB4BE)
        static let textMuted = dynamic(light: 0x8A919D, dark: 0x8A919D)
        static let border = dynamic(light: 0xE3E6EA, dark: 0x2B3038)
        static let borderStrong = dynamic(light: 0xD4D8DE, dark: 0x363C46)
        static let accent = dynamic(light: 0x1688F8, dark: 0x3A9AFF)
        static let accentSoft = dynamic(light: 0xEAF4FF, dark: 0x142A41)
        static let danger = dynamic(light: 0xB42318, dark: 0xF97066)
        static let warning = dynamic(light: 0xB54708, dark: 0xFDB022)
        static let success = dynamic(light: 0x177245, dark: 0x75E0A7)
    }
}

private func dynamic(light: UInt32, dark: UInt32) -> Color {
    Color(UIColor { traits in
        UIColor(hex: traits.userInterfaceStyle == .dark ? dark : light)
    })
}

private extension UIColor {
    convenience init(hex: UInt32) {
        self.init(
            red: CGFloat((hex >> 16) & 0xFF) / 255,
            green: CGFloat((hex >> 8) & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255,
            alpha: 1
        )
    }
}

struct MetricView: View {
    let label: String
    let value: String
    var meta: String?

    var body: some View {
        VStack(alignment: .leading, spacing: DS.space1) {
            Text(label)
                .font(.system(size: DS.fontCaption))
                .foregroundStyle(DS.Colors.textSecondary)
            Text(value)
                .font(.system(size: DS.fontTitle, weight: .semibold, design: .monospaced))
                .foregroundStyle(DS.Colors.textPrimary)
            if let meta {
                Text(meta)
                    .font(.system(size: DS.fontCaption))
                    .foregroundStyle(DS.Colors.textMuted)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct CardModifier: ViewModifier {
    func body(content: Content) -> some View {
        content
            .padding(DS.space4)
            .background(DS.Colors.surface)
            .clipShape(RoundedRectangle(cornerRadius: DS.radius2))
            .overlay(
                RoundedRectangle(cornerRadius: DS.radius2)
                    .stroke(DS.Colors.border, lineWidth: DS.borderWidth)
            )
    }
}

extension View {
    func dsCard() -> some View {
        modifier(CardModifier())
    }
}
