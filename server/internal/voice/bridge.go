package voice

// bridgeAudio connects two established call legs into one conversation: what
// one side says is queued for the other, transcoded between µ-law and A-law
// when the legs negotiated different codecs. This is how «повиси на линии»
// hands the operator over to the person (hold.go): the Realtime model stops
// receiving audio the moment the bridge is up — the humans talk directly and
// Ziz neither listens in nor records (see docs/tasks: этика).
//
// The relay rides the legs' existing machinery: each rtpSession already
// paces its outgoing queue at real time and follows symmetric RTP, so the
// bridge is just two sink swaps — no extra goroutines, no packet surgery.
// Zadarma-side REFER/transfer was deliberately not used: the server bridge
// works with any provider and keeps both legs' SIP state under our control.
func bridgeAudio(a, b *rtpSession) {
	a.SetSink(func(p []byte) { b.Play(transcode(p, a.pt, b.pt)) })
	b.SetSink(func(p []byte) { a.Play(transcode(p, b.pt, a.pt)) })
}
