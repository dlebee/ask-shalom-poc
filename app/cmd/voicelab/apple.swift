// Apple's own speech engine (macOS 26), for the Voice Lab. Reads the path of a WAV file per line (after a +, with hints) and answers
// each with a line of JSON: {"text": ...} or {"error": ...}. Everything runs on this Mac.
import AVFoundation
import Foundation
import Speech

let words = ["Shalom", "Kevaso", "pane", "panes", "silo", "Grok", "Claude", "kubeconfig", "pull request", "endpoint", "session"]

func say(_ d: [String: String]) {
    let b = try! JSONSerialization.data(withJSONObject: d)
    FileHandle.standardOutput.write(b + Data("\n".utf8))
}

func locale() async throws -> Locale {
    guard SpeechTranscriber.isAvailable, let l = await SpeechTranscriber.supportedLocale(equivalentTo: Locale(identifier: "en_US")) else {
        throw NSError(domain: "lab", code: 1, userInfo: [NSLocalizedDescriptionKey: "Apple's speech engine isn't available on this Mac"])
    }
    return l
}

func hear(_ path: String, hints: Bool) async throws -> String {
    let t = SpeechTranscriber(locale: try await locale(), preset: .transcription)
    if let get = try await AssetInventory.assetInstallationRequest(supporting: [t]) { try await get.downloadAndInstall() }
    let a = SpeechAnalyzer(modules: [t], options: .init(priority: .userInitiated, modelRetention: .processLifetime))
    if hints {
        let c = AnalysisContext()
        c.contextualStrings = [.general: words]
        try await a.setContext(c)
    }
    async let all: String = {
        var s = ""
        for try await r in t.results { s += String(r.text.characters) }
        return s
    }()
    let f = try AVAudioFile(forReading: URL(fileURLWithPath: path))
    if let last = try await a.analyzeSequence(from: f) { try await a.finalizeAndFinish(through: last) } else { await a.cancelAndFinishNow() }
    return try await all.trimmingCharacters(in: .whitespacesAndNewlines)
}

while let p = readLine() {
    do { say(["text": try await hear(p.hasPrefix("+") ? String(p.dropFirst()) : p, hints: p.hasPrefix("+"))]) } catch { say(["error": error.localizedDescription]) }
}
