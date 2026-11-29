package voice

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/livecalls"
)

type filteredReply struct {
	audio     []byte
	intent    livecalls.Intent
	heard     string
	confirmed bool
	err       error
}

// runFilteredSession owns VAD and RTP buffering in one goroutine. Slow STT,
// model and TTS requests run separately so a BYE or cancellation wins before
// any returned audio reaches the media queue.
func runFilteredSession(ctx context.Context, req FilteredRequest, media *rtpSession, sip <-chan *sipMsg, onSIP func(*sipMsg) bool) Result {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	frames := make(chan []byte, 128)
	overflow := make(chan struct{}, 1)
	media.SetSink(func(b []byte) {
		select {
		case frames <- b:
		default:
			select {
			case overflow <- struct{}{}:
			default:
			}
		}
	})
	go media.Run(ctx)
	vad, err := newFilteredVAD(media.pt)
	if err != nil {
		return Result{Status: "failed", Summary: "аудио недоступно"}
	}
	replies := make(chan filteredReply, 1)
	synth := func(text string, intent livecalls.Intent) {
		go func() {
			pcm, e := req.TTS.SynthesizePhone(ctx, text)
			var audio []byte
			if e == nil {
				audio, e = phonePCM(pcm, media.pt)
			}
			replies <- filteredReply{audio: audio, intent: intent, err: e}
		}()
	}
	synth(livecalls.Greeting(req.Language, req.Booking.Name)+" "+livecalls.BookingRequest(req.Language, req.Booking), livecalls.Continue)
	busy := true
	confirmedRequest := false
	changedTerms := false
	var condition, acceptedCondition string
	ending := false
	farewellPending := false
	var hold *filteredOwnerHold
	var ownerReply <-chan OwnerDecision
	var pendingDecision *OwnerDecision
	result := Result{Status: "needs_decision", Summary: "итог звонка не подтверждён"}
	var buffer []byte
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return result
		case <-overflow:
			return Result{Status: "failed", Summary: "аудиопоток переполнен"}
		case m, ok := <-sip:
			if !ok {
				return result
			}
			if onSIP != nil && onSIP(m) {
				return result
			}
		case reply := <-replies:
			busy = false
			if reply.err != nil || ctx.Err() != nil {
				return Result{Status: "failed", Summary: "обработка аудио недоступна"}
			}
			if len(reply.audio) == 0 {
				return Result{Status: "failed", Summary: "пустой аудиоответ"}
			}
			media.Play(reply.audio)
			switch reply.intent {
			case livecalls.NeedOwner:
				result = Result{Status: "needs_decision", Summary: "условия требуют решения клиента"}
				condition = strings.TrimSpace(reply.heard)
				hold = newFilteredOwnerHold(time.Now())
				if req.OwnerDecision != nil && strings.TrimSpace(reply.heard) != "" {
					ownerReply = req.OwnerDecision(ctx, reply.heard)
				}
			case livecalls.End:
				if reply.confirmed {
					if changedTerms {
						result = Result{Status: "confirmed_with_condition", Summary: acceptedCondition}
					} else {
						result = Result{Status: "confirmed", Summary: "заведение подтвердило бронирование", StartsAt: req.Booking.Date + " " + req.Booking.Time, People: req.Booking.People}
					}
				}
				ending = true
			case livecalls.ConfirmBooking:
				confirmedRequest = true
			}
		case decision, ok := <-ownerReply:
			ownerReply = nil
			if hold != nil && ok && hold.resolve(time.Now()) {
				pendingDecision = &decision
			}
		case <-tick.C:
			if hold != nil && pendingDecision == nil && hold.expired(time.Now()) {
				hold = nil
				ownerReply = nil
				farewellPending = true
			}
			if hold != nil && pendingDecision != nil && !busy && media.Pending() == 0 {
				decision := *pendingDecision
				pendingDecision = nil
				hold = nil
				busy = true
				switch decision {
				case OwnerAccept:
					changedTerms = true
					acceptedCondition = condition
					confirmedRequest = true
					synth(ownerAccepted(req.Language), livecalls.Continue)
				case OwnerOtherTime:
					confirmedRequest = false
					synth(ownerAskOtherTime(req.Language), livecalls.Continue)
				default:
					result.Summary = "клиент не принял условие"
					synth(ownerDeclined(req.Language), livecalls.End)
				}
			}
			if farewellPending && !busy && media.Pending() == 0 {
				farewellPending = false
				busy = true
				synth(livecalls.Goodbye(req.Language), livecalls.End)
			}
			if ending && !busy && media.Pending() == 0 {
				return result
			}
		case payload := <-frames:
			if hold != nil {
				buffer = nil
				vad.reset()
				if pendingDecision == nil && !busy && media.Pending() == 0 && frameRMS(payload, media.pt) > filteredSpeechRMS && hold.repeat(time.Now()) {
					busy = true
					synth(livecalls.Hold(req.Language), livecalls.Continue)
				}
				continue
			}
			if ending || farewellPending || busy || media.Pending() > 0 {
				buffer = nil
				vad.reset()
				continue
			}
			buffer = append(buffer, payload...)
			if len(buffer) > 4096 {
				return Result{Status: "failed", Summary: "неверный формат аудиопотока"}
			}
			for len(buffer) >= filteredFrameBytes {
				wav, e := vad.feed(buffer[:filteredFrameBytes])
				buffer = buffer[filteredFrameBytes:]
				if e != nil {
					return Result{Status: "failed", Summary: "слишком длинная фраза"}
				}
				if wav == nil {
					continue
				}
				busy = true
				go func(wav []byte, requested bool) {
					heard, e := req.STT.Transcribe(ctx, wav, "audio/wav")
					if e != nil || ctx.Err() != nil {
						replies <- filteredReply{err: errors.New("transcription failed")}
						return
					}
					heard = strings.TrimSpace(strings.ToLower(heard))
					// An explicit post-request booking confirmation is accepted only after
					// our confirmation phrase has finished playing; availability alone is insufficient.
					if requested && (heard == "бронь оформлена" || heard == "забронировали" || heard == "бронь подтверждена") {
						pcm, e := req.TTS.SynthesizePhone(ctx, livecalls.Goodbye(req.Language))
						var a []byte
						if e == nil {
							a, e = phonePCM(pcm, media.pt)
						}
						replies <- filteredReply{audio: a, intent: livecalls.End, heard: heard, confirmed: true, err: e}
						return
					}
					// A direct question gets a fixed server-owned disclosure.
					switch heard {
					case "вы робот?", "вы робот", "вы искусственный интеллект?", "сіз роботсыз ба?":
						pcm, e := req.TTS.SynthesizePhone(ctx, livecalls.Robot(req.Language))
						var a []byte
						if e == nil {
							a, e = phonePCM(pcm, media.pt)
						}
						replies <- filteredReply{audio: a, intent: livecalls.Continue, heard: heard, err: e}
						return
					}
					decision, audio, e := filteredTurnAudio(ctx, req.Model, req.TTS, req.Booking, heard, req.Language, media.pt)
					replies <- filteredReply{audio: audio, intent: decision.Intent, heard: heard, err: e}
				}(wav, confirmedRequest)
				buffer = nil
				break
			}
		}
	}
}
