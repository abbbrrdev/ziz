import AVFoundation
import Foundation
import Speech

/// Listens to the microphone. At the same time it
///   - recognises speech on this Mac (Apple Speech, Russian) and reports the
///     live text, so the person sees what Ziz heard while talking;
///   - reports the loudness for the animation;
///   - keeps a 16 kHz mono WAV — sent to the server only if the Mac can't
///     recognise speech itself (no Siri/Dictation languages, permission denied).
/// Push-to-talk stops it on key release; the island mode stops on silence.
final class Listener {
    var onLevel: ((Float) -> Void)?                     // 0…1, main queue
    var onPartial: ((String) -> Void)?                  // live transcript, main queue
    var onFinished: ((_ text: String, _ wav: Data?) -> Void)? // main queue; text may be empty (then use wav)

    /// Stop by itself after the person stops talking (island mode). Off for push-to-talk.
    var autoStop = true

    private let engine = AVAudioEngine()
    private var converter: AVAudioConverter?
    private let target = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16000, channels: 1, interleaved: true)!
    private var pcm = Data()
    private var running = false
    private var heardSpeech = false
    private var lastLoud = Date()
    private var started = Date()
    private let lock = NSLock()

    private let recognizer = SFSpeechRecognizer(locale: Locale(identifier: "ru-RU"))
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private var task: SFSpeechRecognitionTask?
    private var transcript = ""

    static var hasMicrophone: Bool { AVCaptureDevice.default(for: .audio) != nil }

    static func micPermission() async -> Bool {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: return true
        case .notDetermined: return await AVCaptureDevice.requestAccess(for: .audio)
        default: return false
        }
    }

    static func speechPermission() async -> Bool {
        switch SFSpeechRecognizer.authorizationStatus() {
        case .authorized: return true
        case .notDetermined:
            return await withCheckedContinuation { c in
                SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0 == .authorized) }
            }
        default: return false
        }
    }

    var isRunning: Bool {
        lock.lock()
        defer { lock.unlock() }
        return running
    }

    /// useSpeech: recognise on this Mac (needs the Speech Recognition permission).
    func start(useSpeech: Bool) throws {
        let input = engine.inputNode
        let format = input.outputFormat(forBus: 0)
        guard format.sampleRate > 0, format.channelCount > 0 else { throw ServerError(message: "нет микрофона") }
        converter = AVAudioConverter(from: format, to: target)
        lock.lock()
        pcm = Data()
        transcript = ""
        heardSpeech = false
        lastLoud = Date()
        started = Date()
        running = true
        lock.unlock()

        if useSpeech, let recognizer, recognizer.isAvailable {
            let req = SFSpeechAudioBufferRecognitionRequest()
            req.shouldReportPartialResults = true
            if recognizer.supportsOnDeviceRecognition { req.requiresOnDeviceRecognition = true }
            request = req
            task = recognizer.recognitionTask(with: req) { [weak self] result, _ in
                guard let self, let result else { return }
                let text = result.bestTranscription.formattedString
                self.lock.lock()
                self.transcript = text
                self.lock.unlock()
                DispatchQueue.main.async { self.onPartial?(text) }
            }
        }

        input.installTap(onBus: 0, bufferSize: 1024, format: format) { [weak self] buffer, _ in
            self?.process(buffer)
        }
        engine.prepare()
        try engine.start()
    }

    /// Stops; with send = false everything is thrown away (cancel / the person started typing).
    func stop(send: Bool) {
        lock.lock()
        guard running else { lock.unlock(); return }
        running = false
        lock.unlock()
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        request?.endAudio()
        guard send else {
            task?.cancel()
            task = nil
            request = nil
            return
        }
        // give the recogniser a moment for its final result
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.35) { [weak self] in
            guard let self else { return }
            self.task?.finish()
            self.task = nil
            self.request = nil
            self.lock.lock()
            let text = self.transcript.trimmingCharacters(in: .whitespacesAndNewlines)
            let data = self.pcm
            let spoke = self.heardSpeech
            self.lock.unlock()
            let wav = text.isEmpty && spoke && data.count > 16000 ? Listener.wav(data) : nil
            self.onFinished?(text, wav)
        }
    }

    private func process(_ buffer: AVAudioPCMBuffer) {
        request?.append(buffer)

        var rms: Float = 0
        if let ch = buffer.floatChannelData?[0] {
            let n = Int(buffer.frameLength)
            var sum: Float = 0
            for i in 0..<n { sum += ch[i] * ch[i] }
            rms = n > 0 ? sqrt(sum / Float(n)) : 0
        }
        let level = min(1, rms * 12)
        DispatchQueue.main.async { self.onLevel?(level) }

        if let converter {
            let ratio = target.sampleRate / buffer.format.sampleRate
            let cap = AVAudioFrameCount(Double(buffer.frameLength) * ratio) + 32
            if let out = AVAudioPCMBuffer(pcmFormat: target, frameCapacity: cap) {
                var fed = false
                var err: NSError?
                converter.convert(to: out, error: &err) { _, status in
                    if fed { status.pointee = .noDataNow; return nil }
                    fed = true
                    status.pointee = .haveData
                    return buffer
                }
                if err == nil, let p = out.int16ChannelData?[0] {
                    lock.lock()
                    pcm.append(Data(bytes: p, count: Int(out.frameLength) * 2))
                    lock.unlock()
                }
            }
        }

        let now = Date()
        lock.lock()
        if level > 0.08 {
            heardSpeech = true
            lastLoud = now
        }
        let auto = autoStop
        let done = auto && ((heardSpeech && now.timeIntervalSince(lastLoud) > 1.2) ||
            (!heardSpeech && now.timeIntervalSince(started) > 7)) || now.timeIntervalSince(started) > 60
        lock.unlock()
        if done {
            DispatchQueue.main.async { self.stop(send: true) }
        }
    }

    static func wav(_ pcm: Data) -> Data {
        var d = Data()
        func u32(_ v: UInt32) { var x = v.littleEndian; d.append(Data(bytes: &x, count: 4)) }
        func u16(_ v: UInt16) { var x = v.littleEndian; d.append(Data(bytes: &x, count: 2)) }
        d.append("RIFF".data(using: .ascii)!)
        u32(UInt32(36 + pcm.count))
        d.append("WAVEfmt ".data(using: .ascii)!)
        u32(16); u16(1); u16(1); u32(16000); u32(32000); u16(2); u16(16)
        d.append("data".data(using: .ascii)!)
        u32(UInt32(pcm.count))
        d.append(pcm)
        return d
    }
}

/// Reads answers aloud in Russian (can be turned off in the menu).
@MainActor
final class Speaker {
    private let synth = AVSpeechSynthesizer()
    var enabled: Bool {
        get { UserDefaults.standard.object(forKey: "speak") as? Bool ?? true }
        set { UserDefaults.standard.set(newValue, forKey: "speak") }
    }

    func say(_ text: String) {
        guard enabled else { return }
        let clean = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        synth.stopSpeaking(at: .immediate)
        let u = AVSpeechUtterance(string: clean)
        u.voice = AVSpeechSynthesisVoice(language: "ru-RU")
        u.rate = 0.5
        synth.speak(u)
    }

    func stop() { synth.stopSpeaking(at: .immediate) }
}
