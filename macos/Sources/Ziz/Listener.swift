import AVFoundation
import Foundation

/// Listens to the microphone: reports the loudness (for the animation),
/// notices when the person starts and stops talking, and gives back a
/// 16 kHz mono WAV of what was said.
final class Listener {
    var onLevel: ((Float) -> Void)?          // 0…1, on the main queue
    var onFinished: ((Data?) -> Void)?       // WAV, or nil if nothing was said; on the main queue

    private let engine = AVAudioEngine()
    private var converter: AVAudioConverter?
    private let target = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16000, channels: 1, interleaved: true)!
    private var pcm = Data()
    private var running = false
    private var heardSpeech = false
    private var lastLoud = Date()
    private var started = Date()
    private let lock = NSLock()

    /// Is there a microphone at all?
    static var hasMicrophone: Bool {
        AVCaptureDevice.default(for: .audio) != nil
    }

    static func permission() async -> Bool {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: return true
        case .notDetermined: return await AVCaptureDevice.requestAccess(for: .audio)
        default: return false
        }
    }

    func start() throws {
        let input = engine.inputNode
        let format = input.outputFormat(forBus: 0)
        guard format.sampleRate > 0, format.channelCount > 0 else { throw ServerError(message: "нет микрофона") }
        converter = AVAudioConverter(from: format, to: target)
        lock.lock()
        pcm = Data()
        heardSpeech = false
        lastLoud = Date()
        started = Date()
        running = true
        lock.unlock()

        input.installTap(onBus: 0, bufferSize: 2048, format: format) { [weak self] buffer, _ in
            self?.process(buffer)
        }
        engine.prepare()
        try engine.start()
    }

    /// Stops listening; with send = false the recording is thrown away (the person started typing).
    func stop(send: Bool) {
        lock.lock()
        guard running else { lock.unlock(); return }
        running = false
        let data = pcm
        let spoke = heardSpeech
        lock.unlock()
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        guard send else { return }
        let wav = spoke && data.count > 16000 ? Listener.wav(data) : nil // at least half a second
        DispatchQueue.main.async { self.onFinished?(wav) }
    }

    var isRunning: Bool {
        lock.lock()
        defer { lock.unlock() }
        return running
    }

    private func process(_ buffer: AVAudioPCMBuffer) {
        // loudness for the animation and for "has the person stopped talking?"
        var rms: Float = 0
        if let ch = buffer.floatChannelData?[0] {
            let n = Int(buffer.frameLength)
            var sum: Float = 0
            for i in 0..<n { sum += ch[i] * ch[i] }
            rms = n > 0 ? sqrt(sum / Float(n)) : 0
        }
        let level = min(1, rms * 12)
        DispatchQueue.main.async { self.onLevel?(level) }

        // convert to 16 kHz mono 16-bit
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

        // voice activity: speech → silence for 1.2 s → done; nothing at all for 7 s → give up; 30 s max
        let now = Date()
        lock.lock()
        if level > 0.08 {
            heardSpeech = true
            lastLoud = now
        }
        let done = (heardSpeech && now.timeIntervalSince(lastLoud) > 1.2) ||
            (!heardSpeech && now.timeIntervalSince(started) > 7) ||
            now.timeIntervalSince(started) > 30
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
