package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/plugins/audiocapture"

	"github.com/Annezx/TelegramGO/internal/audiox"
	"github.com/Annezx/TelegramGO/internal/domain"
)

const (
	voiceRecordSampleRate = 24000
	voiceRecordMaxSamples = voiceRecordSampleRate * 600 // cap at 10 minutes
	voiceRecordBarCount   = 28
)

type voicePlaybackSession struct {
	msgKey     int64
	player     *audio.Player
	stopTicker chan struct{}
	once       sync.Once
}

func (s *voicePlaybackSession) close() {
	s.once.Do(func() {
		if s.stopTicker != nil {
			close(s.stopTicker)
		}
		if s.player != nil {
			s.player.Stop()
			s.player.Close()
		}
	})
}

type voiceRecordSession struct {
	rec        *audiocapture.Recorder
	sampleRate int
	startedAt  time.Time
	stopTicker chan struct{}
	once       sync.Once

	samplesMu sync.Mutex
	samples   []float32
	levels    []float32
}

func (r *voiceRecordSession) stop() ([]float32, int) {
	r.once.Do(func() {
		if r.stopTicker != nil {
			close(r.stopTicker)
		}
		if r.rec != nil {
			_ = r.rec.Stop()
			_ = r.rec.Close()
		}
	})
	r.samplesMu.Lock()
	out := append([]float32(nil), r.samples...)
	r.samplesMu.Unlock()
	return out, r.sampleRate
}

// TogglePlayVoice plays or pauses a voice message, automatically downloading it first if not cached locally.
func (m *AccountManager) TogglePlayVoice(msg domain.Message) {
	if msg.Media == nil || msg.Media.Kind != domain.MediaVoice {
		return
	}
	key := msg.StableKey()

	m.voiceMu.Lock()
	if m.voicePlay != nil && m.voicePlay.msgKey == key && m.voicePlay.player != nil {
		p := m.voicePlay.player
		if p.Playing() {
			p.Pause()
			m.voiceMu.Unlock()
			m.post(func() {
				m.State.PlayingVoiceActive.Set(false)
			})
			return
		}
		dur := p.Duration()
		if dur > 0 && p.Position() >= dur-80*time.Millisecond {
			p.Seek(0)
		}
		p.Play()
		m.voiceMu.Unlock()
		m.post(func() {
			m.State.PlayingVoiceActive.Set(true)
		})
		return
	}
	m.voiceMu.Unlock()

	m.startVoiceForMessage(msg, -1)
}

// SeekVoice jumps directly to a fractional position in [0, 1] inside a voice message's waveform.
func (m *AccountManager) SeekVoice(msg domain.Message, fraction float64) {
	if msg.Media == nil || msg.Media.Kind != domain.MediaVoice {
		return
	}
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}
	key := msg.StableKey()

	m.voiceMu.Lock()
	if m.voicePlay != nil && m.voicePlay.msgKey == key && m.voicePlay.player != nil {
		p := m.voicePlay.player
		dur := p.Duration()
		if dur <= 0 && msg.Media.Duration > 0 {
			dur = time.Duration(msg.Media.Duration * float64(time.Second))
		}
		target := time.Duration(fraction * float64(dur))
		p.Seek(target)
		m.voiceMu.Unlock()
		m.post(func() {
			m.State.PlayingVoicePos.Set(target.Seconds())
		})
		return
	}
	m.voiceMu.Unlock()

	m.startVoiceForMessage(msg, fraction)
}

// CycleVoiceSpeed cycles voice playback speed between 1.0x -> 1.5x -> 2.0x -> 1.0x with pitch preservation.
func (m *AccountManager) CycleVoiceSpeed() {
	cur := m.State.PlayingVoiceSpeed.Peek()
	next := 1.0
	switch {
	case math.Abs(cur-1.0) < 0.05:
		next = 1.5
	case math.Abs(cur-1.5) < 0.05:
		next = 2.0
	default:
		next = 1.0
	}

	m.voiceMu.Lock()
	if m.voicePlay != nil && m.voicePlay.player != nil {
		m.voicePlay.player.SetPreservesPitch(true)
		m.voicePlay.player.SetSpeed(next)
	}
	m.voiceMu.Unlock()

	m.post(func() {
		m.State.PlayingVoiceSpeed.Set(next)
	})
}

// StopVoicePlayback stops and releases any active voice player.
func (m *AccountManager) StopVoicePlayback() {
	m.voiceMu.Lock()
	prev := m.voicePlay
	m.voicePlay = nil
	m.voiceMu.Unlock()

	if prev != nil {
		prev.close()
	}
	m.post(func() {
		m.State.PlayingVoiceKey.Set(0)
		m.State.PlayingVoiceActive.Set(false)
		m.State.PlayingVoicePos.Set(0)
		m.State.PlayingVoiceDur.Set(0)
	})
}

func (m *AccountManager) startVoiceForMessage(msg domain.Message, seekFraction float64) {
	if msg.Media == nil {
		return
	}
	key := msg.StableKey()
	peer := msg.Peer
	if peer.IsZero() {
		peer = m.State.ActivePeer.Peek()
	}

	// Fast path: already cached on disk.
	if msg.Media.LocalPath != "" {
		if _, err := os.Stat(msg.Media.LocalPath); err == nil {
			m.openAndPlayVoiceFile(key, msg.Media.LocalPath, msg.Media.Duration, seekFraction)
			return
		}
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Backend == nil || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	fileKey := msg.Media.FileKey
	if fileKey == "" {
		fileKey = fmt.Sprintf("voice_%d", key)
	}
	if cachedPath, found := rt.Cache.LookupMedia(fileKey); found {
		m.mu.Unlock()
		m.updateMessageMediaProgress(id, peer, key, 1, cachedPath, false, "")
		m.openAndPlayVoiceFile(key, cachedPath, msg.Media.Duration, seekFraction)
		return
	}
	destPath := filepath.Join(rt.Cache.MediaDir(), sanitizeFileName(fileKey+".ogg"))
	b := rt.Backend
	mediaCopy := latestCachedMediaLocatorLocked(rt, peer, msg.ID, *msg.Media)
	mediaCopy.FileKey = fileKey
	m.mu.Unlock()

	m.updateMessageMediaProgress(id, peer, key, 0.1, "", true, "")
	m.goRun(func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 45*time.Second)
		defer cancel()
		localPath, _, err := m.downloadMediaWithFileRefRefresh(ctx, id, peer, b, msg, mediaCopy, destPath, func(p float64) {
			m.updateMessageMediaProgress(id, peer, key, p, "", true, "")
		})
		if err != nil {
			errMsg := formatMediaDownloadError(err)
			m.updateMessageMediaProgress(id, peer, key, 0, "", false, errMsg)
			m.showNotice("语音下载失败：" + errMsg)
			return
		}
		var sizeBytes int64
		if stat, serr := os.Stat(localPath); serr == nil {
			sizeBytes = stat.Size()
		}
		m.mu.Lock()
		if rt, ok := m.runtimes[id]; ok && rt.Cache != nil {
			_ = rt.Cache.PutMedia(fileKey, localPath, "audio/ogg", sizeBytes)
			_ = rt.Cache.PruneMediaLRU(mediaCacheMaxBytes)
		}
		stillActive := m.activeID == id
		m.mu.Unlock()

		m.updateMessageMediaProgress(id, peer, key, 1, localPath, false, "")
		if stillActive {
			m.openAndPlayVoiceFile(key, localPath, mediaCopy.Duration, seekFraction)
		}
	})
}

func (m *AccountManager) openAndPlayVoiceFile(msgKey int64, localPath string, fallbackDur float64, seekFraction float64) {
	f, err := os.Open(localPath)
	if err != nil {
		m.showNotice("无法打开语音文件：" + err.Error())
		return
	}
	player, err := audio.OpenStream(f)
	if err != nil {
		_ = f.Close()
		m.showNotice("无法解码语音消息：" + err.Error())
		return
	}

	durSec := player.Duration().Seconds()
	if durSec <= 0 {
		durSec = fallbackDur
	}
	if durSec <= 0 {
		durSec = 1.0
	}

	speed := m.State.PlayingVoiceSpeed.Peek()
	if speed <= 0 {
		speed = 1.0
	}
	player.SetPreservesPitch(true)
	player.SetSpeed(speed)
	if seekFraction >= 0 && seekFraction <= 1 {
		player.Seek(time.Duration(seekFraction * durSec * float64(time.Second)))
	}

	sess := &voicePlaybackSession{
		msgKey:     msgKey,
		player:     player,
		stopTicker: make(chan struct{}),
	}

	m.voiceMu.Lock()
	prev := m.voicePlay
	m.voicePlay = sess
	m.voiceMu.Unlock()
	if prev != nil {
		prev.close()
	}

	player.OnEnd(func() {
		m.voiceMu.Lock()
		isCurrent := m.voicePlay == sess
		m.voiceMu.Unlock()
		if !isCurrent {
			return
		}
		m.post(func() {
			if m.State.PlayingVoiceKey.Peek() == msgKey {
				m.State.PlayingVoiceActive.Set(false)
				m.State.PlayingVoicePos.Set(0)
			}
		})
	})

	player.Play()
	startPos := player.Position().Seconds()
	m.post(func() {
		m.State.PlayingVoiceKey.Set(msgKey)
		m.State.PlayingVoiceDur.Set(durSec)
		m.State.PlayingVoicePos.Set(startPos)
		m.State.PlayingVoiceActive.Set(true)
	})

	m.goRun(func() {
		ticker := time.NewTicker(60 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-sess.stopTicker:
				return
			case <-m.rootCtx.Done():
				return
			case <-ticker.C:
				m.voiceMu.Lock()
				active := m.voicePlay == sess && sess.player != nil
				var pos float64
				var playing bool
				if active {
					pos = sess.player.Position().Seconds()
					playing = sess.player.Playing()
				}
				m.voiceMu.Unlock()
				if !active {
					return
				}
				if playing {
					m.post(func() {
						if m.State.PlayingVoiceKey.Peek() == msgKey {
							m.State.PlayingVoicePos.Set(pos)
						}
					})
				}
			}
		}
	})
}

// StartVoiceRecording opens the microphone via MyGo's native WASAPI/CoreAudio/PulseAudio capture
// and streams live rolling waveform levels to the composer bar.
func (m *AccountManager) StartVoiceRecording() {
	peer := m.State.ActivePeer.Peek()
	if peer.IsZero() {
		return
	}

	// Pause any playing voice message while recording.
	m.StopVoicePlayback()

	m.voiceMu.Lock()
	if m.voiceRec != nil {
		m.voiceMu.Unlock()
		return
	}
	backend := m.audioBackend
	m.voiceMu.Unlock()

	recSess := &voiceRecordSession{
		sampleRate: voiceRecordSampleRate,
		startedAt:  time.Now(),
		stopTicker: make(chan struct{}),
		levels:     make([]float32, voiceRecordBarCount),
	}
	for i := range recSess.levels {
		recSess.levels[i] = 0.14
	}

	opts := audiocapture.Options{
		Format: audiocapture.Format{
			SampleRate: voiceRecordSampleRate,
			Channels:   1,
		},
		FrameDuration: 20 * time.Millisecond,
		HighPass:      true,
		Backend:       backend,
		OnSamples: func(samples []float32, _ audiocapture.FrameInfo) {
			if len(samples) == 0 {
				return
			}
			lvl := audiocapture.ComputeLevel(samples)
			bar := float32(math.Pow(min(float64(lvl.RMS)*3.2+float64(lvl.Peak)*0.45, 1.0), 0.7))
			if bar < 0.14 {
				bar = 0.14
			}
			if bar > 1.0 {
				bar = 1.0
			}
			recSess.samplesMu.Lock()
			if len(recSess.samples)+len(samples) <= voiceRecordMaxSamples {
				recSess.samples = append(recSess.samples, samples...)
			}
			copy(recSess.levels, recSess.levels[1:])
			recSess.levels[len(recSess.levels)-1] = bar
			recSess.samplesMu.Unlock()
		},
		OnError: func(err error) {
			if err != nil {
				m.showNotice("录音中断：" + err.Error())
			}
		},
	}

	rec, err := audiocapture.Open(opts)
	if err != nil {
		m.showNotice("无法打开麦克风：" + err.Error() + "（也可点击回形针发送音频文件）")
		return
	}
	if err := rec.Start(); err != nil {
		_ = rec.Close()
		m.showNotice("无法启动麦克风录音：" + err.Error())
		return
	}
	recSess.rec = rec

	m.voiceMu.Lock()
	if m.voiceRec != nil {
		m.voiceMu.Unlock()
		recSess.stop()
		return
	}
	m.voiceRec = recSess
	m.voiceMu.Unlock()

	recSess.samplesMu.Lock()
	initLevels := append([]float32(nil), recSess.levels...)
	recSess.samplesMu.Unlock()
	m.post(func() {
		m.State.RecordingVoice.Set(true)
		m.State.RecordingDuration.Set(0)
		m.State.RecordingLevels.Set(initLevels)
	})

	m.goRun(func() {
		ticker := time.NewTicker(60 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-recSess.stopTicker:
				return
			case <-m.rootCtx.Done():
				return
			case <-ticker.C:
				recSess.samplesMu.Lock()
				lvls := append([]float32(nil), recSess.levels...)
				dur := float64(len(recSess.samples)) / float64(recSess.sampleRate)
				recSess.samplesMu.Unlock()
				if dur <= 0 {
					dur = time.Since(recSess.startedAt).Seconds()
				}
				m.post(func() {
					if m.State.RecordingVoice.Peek() {
						m.State.RecordingDuration.Set(dur)
						m.State.RecordingLevels.Set(lvls)
					}
				})
			}
		}
	})
}

// CancelVoiceRecording stops the microphone and discards the in-progress recording.
func (m *AccountManager) CancelVoiceRecording() {
	m.voiceMu.Lock()
	rec := m.voiceRec
	m.voiceRec = nil
	m.voiceMu.Unlock()

	if rec != nil {
		rec.stop()
	}
	m.post(func() {
		m.State.RecordingVoice.Set(false)
		m.State.RecordingDuration.Set(0)
		m.State.RecordingLevels.Set(nil)
	})
}

// FinishAndSendVoiceRecording stops recording, encodes the captured PCM to RFC 7845 Ogg Opus,
// computes Telegram's 5-bit waveform, and uploads it as an authentic Telegram voice message.
func (m *AccountManager) FinishAndSendVoiceRecording() {
	m.voiceMu.Lock()
	rec := m.voiceRec
	m.voiceRec = nil
	m.voiceMu.Unlock()

	m.post(func() {
		m.State.RecordingVoice.Set(false)
		m.State.RecordingDuration.Set(0)
		m.State.RecordingLevels.Set(nil)
	})

	if rec == nil {
		return
	}
	samples, sampleRate := rec.stop()
	if len(samples) < sampleRate/5 {
		m.showNotice("录音时长过短，已取消发送")
		return
	}

	peer := m.State.ActivePeer.Peek()
	replyTo := m.State.ReplyToID.Peek()
	replyPreview := m.State.ReplyPreview.Peek()
	if peer.IsZero() {
		return
	}

	m.mu.Lock()
	id := m.activeID
	rt, ok := m.runtimes[id]
	if !ok || rt.Cache == nil {
		m.mu.Unlock()
		return
	}
	mediaDir := rt.Cache.MediaDir()
	senderID := rt.Profile.UserID
	senderName := rt.Profile.DisplayName()
	b := rt.Backend
	m.mu.Unlock()

	m.goRun(func() {
		fileName := fmt.Sprintf("voice_%d.ogg", time.Now().UnixMilli())
		destPath := filepath.Join(mediaDir, fileName)
		durSec, waveform, err := audiox.EncodePCMFloat32ToOggOpusFile(destPath, sampleRate, samples)
		if err != nil {
			m.showNotice("语音编码失败：" + err.Error())
			return
		}
		var sizeBytes int64
		if stat, serr := os.Stat(destPath); serr == nil {
			sizeBytes = stat.Size()
		}

		localID := -m.nextLocalID.Add(1)
		randomID := time.Now().UnixNano()
		fileKey := fmt.Sprintf("voice_local_%d", -localID)
		optimistic := domain.Message{
			ID:           localID,
			LocalID:      localID,
			Peer:         peer,
			SenderID:     senderID,
			SenderName:   senderName,
			Outgoing:     true,
			Date:         time.Now(),
			ReplyToID:    replyTo,
			ReplyPreview: replyPreview,
			Status:       domain.StatusSending,
			RandomID:     randomID,
			Media: &domain.MediaAttachment{
				Kind:        domain.MediaVoice,
				IsDocument:  true,
				FileKey:     fileKey,
				FileName:    fileName,
				MimeType:    "audio/ogg",
				SizeBytes:   sizeBytes,
				Duration:    durSec,
				Waveform:    waveform,
				LocalPath:   destPath,
				Progress:    0.1,
				Downloading: true,
			},
		}

		m.mu.Lock()
		rt, ok := m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		_ = rt.Cache.PutMedia(fileKey, destPath, "audio/ogg", sizeBytes)
		msgs := append(rt.Cache.Messages(peer), optimistic)
		_ = rt.Cache.SaveMessages(peer, msgs)

		dialogs := rt.Cache.Dialogs()
		for i := range dialogs {
			if dialogs[i].Peer == peer {
				dialogs[i].LastMessageID = localID
				dialogs[i].LastMessageSender = senderName
				dialogs[i].LastMessageText = "[语音消息]"
				dialogs[i].LastMessageAt = optimistic.Date
				break
			}
		}
		sortDialogs(dialogs)
		_ = rt.Cache.SaveDialogs(dialogs)
		stillActive := m.activeID == id
		m.mu.Unlock()

		if stillActive {
			m.post(func() {
				m.State.ReplyToID.Set(0)
				m.State.ReplyPreview.Set("")
				if m.State.ActivePeer.Peek() == peer {
					m.State.Messages.Set(msgs)
				}
				m.State.Dialogs.Set(dialogs)
			})
		}

		if b == nil {
			return
		}
		ctx, cancel := context.WithTimeout(m.rootCtx, 2*time.Minute)
		defer cancel()
		sent, err := b.SendVoice(ctx, peer, destPath, durSec, waveform, replyTo, randomID, func(progress float64) {
			m.updateMessageMediaProgress(id, peer, localID, progress, destPath, true, "")
		})

		m.mu.Lock()
		rt, ok = m.runtimes[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		cur := rt.Cache.Messages(peer)
		for i := range cur {
			if cur[i].LocalID == localID {
				if err != nil {
					cur[i].Status = domain.StatusFailed
					if cur[i].Media != nil {
						cur[i].Media.Downloading = false
						cur[i].Media.Error = err.Error()
					}
				} else if sent != nil {
					cur[i].ID = sent.ID
					cur[i].Date = sent.Date
					cur[i].Status = domain.StatusSent
					if cur[i].Media != nil {
						cur[i].Media.Downloading = false
						cur[i].Media.Progress = 1
						if sent.Media != nil && sent.Media.FileKey != "" {
							cur[i].Media.FileKey = sent.Media.FileKey
							_ = rt.Cache.PutMedia(sent.Media.FileKey, destPath, "audio/ogg", sizeBytes)
						}
					}
				}
				break
			}
		}
		_ = rt.Cache.SaveMessages(peer, cur)
		stillActive = m.activeID == id
		m.mu.Unlock()

		if stillActive {
			m.post(func() {
				if m.State.ActivePeer.Peek() == peer {
					m.State.Messages.Set(cur)
				}
			})
		}
	})
}
