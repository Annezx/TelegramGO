package tgview

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

var (
	svgVoiceTrash = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><polyline points="3.5 6 5.5 6 20.5 6"/><path d="M18.8 6l-.9 13a2 2 0 0 1-2 1.8H8.1a2 2 0 0 1-2-1.8L5.2 6"/><path d="M9 6V4.2A1.2 1.2 0 0 1 10.2 3h3.6A1.2 1.2 0 0 1 15 4.2V6"/><line x1="10" y1="10.5" x2="10" y2="16.2"/><line x1="14" y1="10.5" x2="14" y2="16.2"/></svg>`))

	// Voice message bubble adaptive palette (macOS Telegram light & dark contrast tuned).
	voiceWavePlayedIn    = s.LightDark(s.Hex("#007AFF"), s.Hex("#0A84FF"))
	voiceWaveUnplayedIn  = s.LightDark(s.RGBA(15, 23, 42, 0.16), s.RGBA(255, 255, 255, 0.22))
	voiceWavePlayedOut   = s.LightDark(s.Hex("#007AFF"), s.Hex("#FFFFFF"))
	voiceWaveUnplayedOut = s.LightDark(s.RGBA(0, 122, 255, 0.24), s.RGBA(255, 255, 255, 0.34))

	voicePlayBgIn       = colorBrand
	voicePlayBgInHover  = colorBrandHover
	voicePlayFgIn       = s.Hex("#FFFFFF")
	voicePlayBgOut      = s.LightDark(s.Hex("#007AFF"), s.RGBA(255, 255, 255, 0.94))
	voicePlayBgOutHover = s.LightDark(s.Hex("#0066D6"), s.Hex("#FFFFFF"))
	voicePlayFgOut      = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#0E4E8E"))

	voiceMetaOut         = s.LightDark(s.Hex("#566E88"), s.RGBA(224, 240, 255, 0.80))
	voiceSpeedBgIn       = s.LightDark(s.RGBA(0, 122, 255, 0.12), s.RGBA(10, 132, 255, 0.24))
	voiceSpeedBgInHover  = s.LightDark(s.RGBA(0, 122, 255, 0.22), s.RGBA(10, 132, 255, 0.34))
	voiceSpeedFgIn       = colorBrand
	voiceSpeedBgOut      = s.LightDark(s.RGBA(0, 122, 255, 0.14), s.RGBA(255, 255, 255, 0.20))
	voiceSpeedBgOutHover = s.LightDark(s.RGBA(0, 122, 255, 0.24), s.RGBA(255, 255, 255, 0.30))
	voiceSpeedFgOut      = s.LightDark(s.Hex("#007AFF"), s.Hex("#FFFFFF"))

	// Live voice recording capsule styling.
	voiceRecAccent       = s.LightDark(s.Hex("#FF3B30"), s.Hex("#FF453A"))
	voiceRecPillBorder   = s.LightDark(s.RGBA(255, 59, 48, 0.26), s.RGBA(255, 69, 58, 0.36))
	voiceRecCancelBorder = s.LightDark(s.RGBA(255, 59, 48, 0.24), s.RGBA(255, 69, 58, 0.32))
)

const voiceBubbleBarCount = 36

type voicePlaySnap struct {
	isMine bool
	active bool
	step   int
}

// renderVoiceBubble renders a macOS Telegram-style interactive voice message bubble with
// circular Play/Pause control, 36-bar clickable/draggable waveform scrubbing, elapsed clock,
// and pitch-preserved playback speed toggle (1x / 1.5x / 2x).
func renderVoiceBubble(mgr *app.AccountManager, msg domain.Message) {
	media := *msg.Media
	msgKey := msg.StableKey()
	bars := domain.UnpackWaveform(media.Waveform, voiceBubbleBarCount)

	playBg := voicePlayBgIn
	playHover := voicePlayBgInHover
	playFg := voicePlayFgIn
	wavePlayed := voiceWavePlayedIn
	waveUnplayed := voiceWaveUnplayedIn
	metaColor := colorBubbleMuted
	speedBg := voiceSpeedBgIn
	speedHover := voiceSpeedBgInHover
	speedFg := voiceSpeedFgIn
	if msg.Outgoing {
		playBg = voicePlayBgOut
		playHover = voicePlayBgOutHover
		playFg = voicePlayFgOut
		wavePlayed = voiceWavePlayedOut
		waveUnplayed = voiceWaveUnplayedOut
		metaColor = voiceMetaOut
		speedBg = voiceSpeedBgOut
		speedHover = voiceSpeedBgOutHover
		speedFg = voiceSpeedFgOut
	}

	ui.Column().Style(s.Of(s.Width(272), s.Gap(4))).Children(func() {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(10))).Children(func() {
			// Circular Play / Pause / Transfer progress button.
			ui.ButtonBase().
				Label("播放语音 " + media.FileName).
				Tooltip("点击播放或暂停语音消息").
				Style(s.Of(
					s.Size(40, 40),
					s.NoShrink(true),
					s.Radius(20),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Background(playBg),
					s.Hover(s.Background(playHover)),
					shadowGlassControl,
				)).
				OnClick(func() {
					mgr.TogglePlayVoice(msg)
				}).
				Children(func() {
					if media.Downloading {
						pct := int(math.Round(media.Progress * 100))
						ui.Text(fmt.Sprintf("%d%%", pct)).Style(s.Of(
							s.FontSize(11),
							s.FontWeight(s.Bold),
							s.TextColor(playFg),
						))
						return
					}
					ui.Icon(func() *ui.SVG {
						if mgr.State.PlayingVoiceKey.Get() == msgKey && mgr.State.PlayingVoiceActive.Get() {
							return svgPauseBars
						}
						return svgPlayTriangle
					}).Style(s.Of(
						s.Size(18, 18),
						s.TextColor(playFg),
					))
				})

			// Right column: interactive 36-bar waveform + elapsed clock & speed pill.
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(4))).Children(func() {
				var wfEl ui.Element
				var scrubbing bool
				seekAt := func(localX float32) {
					b := wfEl.Bounds()
					if b.W <= 1 {
						return
					}
					frac := float64(localX) / float64(b.W)
					mgr.SeekVoice(msg, frac)
				}

				wfEl = ui.Box().
					Label("语音波形 " + media.FileName).
					Tooltip("点击或拖动波形跳转播放进度").
					Style(s.Of(
						s.Width(s.Fill),
						s.Height(26),
						s.Cursor(s.CursorPointer),
					)).
					OnPointer(func(ev ui.PointerEvent) {
						switch ev.Kind {
						case ui.PointerPress:
							if ev.Button == 0 {
								scrubbing = true
								seekAt(ev.X)
							}
						case ui.PointerMove:
							if scrubbing {
								seekAt(ev.X)
							}
						case ui.PointerRelease, ui.PointerCancel:
							scrubbing = false
						}
					}).
					Draw(func(p *ui.Painter, r ui.Rect) {
						n := len(bars)
						if n == 0 || r.W <= 4 || r.H <= 4 {
							return
						}
						var prog float64
						if mgr.State.PlayingVoiceKey.Peek() == msgKey {
							dur := mgr.State.PlayingVoiceDur.Peek()
							if dur <= 0 {
								dur = media.Duration
							}
							if dur > 0 {
								prog = mgr.State.PlayingVoicePos.Peek() / dur
								if prog < 0 {
									prog = 0
								}
								if prog > 1 {
									prog = 1
								}
							}
						}

						slot := r.W / float32(n)
						barW := slot * 0.56
						if barW < 2.0 {
							barW = 2.0
						}
						if barW > 3.2 {
							barW = 3.2
						}
						radius := barW / 2
						maxH := r.H - 4
						if maxH < 6 {
							maxH = r.H
						}

						for i, amp := range bars {
							norm := amp
							if norm < 0.12 {
								norm = 0.12
							}
							if norm > 1.0 {
								norm = 1.0
							}
							h := float32(4.0) + norm*(maxH-4.0)
							if h > maxH {
								h = maxH
							}
							x := r.X + float32(i)*slot + (slot-barW)/2
							y := r.Y + (r.H-h)/2

							c := waveUnplayed
							if prog > 0 {
								barCenter := (float64(i) + 0.5) / float64(n)
								if barCenter <= prog || i == 0 {
									c = wavePlayed
								}
							}
							p.Fill(ui.Rect{X: x, Y: y, W: barW, H: h}, c, radius)
						}
					})

				ui.Watch(func() voicePlaySnap {
					if mgr.State.PlayingVoiceKey.Get() != msgKey {
						return voicePlaySnap{}
					}
					dur := mgr.State.PlayingVoiceDur.Get()
					if dur <= 0 {
						dur = media.Duration
					}
					pos := mgr.State.PlayingVoicePos.Get()
					step := 0
					if dur > 0 {
						step = int(math.Round((pos / dur) * 200))
					}
					return voicePlaySnap{
						isMine: true,
						active: mgr.State.PlayingVoiceActive.Get(),
						step:   step,
					}
				}, func(_, _ voicePlaySnap) {
					wfEl.Repaint()
				})

				// Bottom metadata row: clock / byte size + pitch-preserved playback speed pill.
				ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6))).Children(func() {
					ui.Text(func() string {
						total := media.Duration
						if mgr.State.PlayingVoiceKey.Get() == msgKey {
							if d := mgr.State.PlayingVoiceDur.Get(); d > 0 {
								total = d
							}
							pos := mgr.State.PlayingVoicePos.Get()
							return fmt.Sprintf("%s / %s", formatVoiceSeconds(pos), formatVoiceSeconds(total))
						}
						durStr := formatVoiceSeconds(total)
						if media.Downloading {
							return durStr + " · 传输中…"
						}
						if media.SizeBytes > 0 {
							return durStr + " · " + formatByteSize(media.SizeBytes)
						}
						return durStr + " · 语音消息"
					}).Style(s.Of(
						s.FontSize(11),
						s.TextColor(metaColor),
						s.SingleLine(true),
					))

					ui.Spacer()

					ui.Show(func() bool {
						return mgr.State.PlayingVoiceKey.Get() == msgKey
					}, func() {
						ui.ButtonBase().
							Label("语音倍速").
							Tooltip("切换语音播放速度 (1x / 1.5x / 2x)").
							Style(s.Of(
								s.Padding(2, 7),
								s.Radius(9),
								s.Background(speedBg),
								s.Hover(s.Background(speedHover)),
								s.Align(s.Center),
								s.Justify(s.Center),
							)).
							OnClick(func() {
								mgr.CycleVoiceSpeed()
							}).
							Children(func() {
								ui.Text(func() string {
									return formatVoiceSpeed(mgr.State.PlayingVoiceSpeed.Get())
								}).Style(s.Of(
									s.FontSize(10),
									s.FontWeight(s.Semibold),
									s.TextColor(speedFg),
								))
							})
					})
				})
			})
		})

		if media.Error != "" {
			ui.Text("语音传输失败：" + media.Error).Style(s.Of(
				s.FontSize(11),
				s.TextColor(s.Palette.Danger),
			))
		}
	})
}

// voiceRecordingComposerBar renders the live macOS Liquid Glass recording controls directly inside
// the 62-DIP bottom composer row so bottom dock alignment with the left account switcher stays exact.
func voiceRecordingComposerBar(mgr *app.AccountManager) {
	// Left circular crimson-tinted Liquid Glass Cancel button.
	ui.ButtonBase().
		Label("取消录音").
		Tooltip("取消并丢弃当前录音").
		Material(glassMatDangerBtn).
		Style(s.Of(
			s.Size(42, 42),
			s.NoShrink(true),
			s.Radius(21),
			s.BorderColor(voiceRecCancelBorder),
			s.BorderWidth(1),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.TextColor(voiceRecAccent),
			shadowGlassControl,
			s.Hover(s.Background(colorDangerBg)),
		)).
		OnClick(func() {
			mgr.CancelVoiceRecording()
		}).
		Children(func() {
			ui.Icon(svgVoiceTrash).Style(s.Size(19, 19))
		})

	// Center 42-DIP Liquid Glass Live Recording Capsule with pulsing dot, timer, and rolling waveform.
	ui.Row().
		Material(glassMatPill).
		Label("语音录制胶囊").
		Style(s.Of(
			s.Grow(1),
			s.MinWidth(0),
			s.Height(42),
			s.Radius(21),
			s.BorderColor(voiceRecPillBorder),
			s.BorderWidth(1),
			s.Padding(0, 14),
			s.Align(s.Center),
			s.Gap(10),
			shadowGlassControl,
		)).
		Children(func() {
			// Pulsing Apple crimson live indicator dot.
			var dotEl ui.Element
			dotEl = ui.Box().
				Style(s.Of(s.Size(14, 14), s.NoShrink(true))).
				Draw(func(p *ui.Painter, r ui.Rect) {
					t := mgr.State.RecordingDuration.Peek()
					pulse := 0.5 + 0.5*math.Sin(t*6.0)
					haloAlpha := float32(0.16 + 0.22*pulse)
					haloColor := s.LightDark(
						s.RGBA(255, 59, 48, haloAlpha),
						s.RGBA(255, 69, 58, haloAlpha+0.06),
					)
					p.Fill(r, haloColor, r.W/2)
					core := ui.Rect{X: r.X + 3, Y: r.Y + 3, W: r.W - 6, H: r.H - 6}
					p.Fill(core, voiceRecAccent, core.W/2)
				})
			ui.Watch(func() int {
				return int(math.Floor(mgr.State.RecordingDuration.Get() * 15))
			}, func(_, _ int) {
				dotEl.Repaint()
			})

			// Monotonic live recording clock (0:00.0).
			ui.Text(func() string {
				return formatVoiceRecordClock(mgr.State.RecordingDuration.Get())
			}).Style(s.Of(
				s.FontSize(13),
				s.FontWeight(s.Semibold),
				s.TextColor(colorBubbleText),
				s.NoShrink(true),
			))

			// Rolling 28-bar live microphone input waveform.
			var liveWfEl ui.Element
			liveWfEl = ui.Box().
				Label("实时录音波形").
				Style(s.Of(
					s.Grow(1),
					s.MinWidth(0),
					s.Height(26),
				)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					levels := mgr.State.RecordingLevels.Peek()
					n := len(levels)
					if n == 0 || r.W <= 4 || r.H <= 4 {
						return
					}
					slot := r.W / float32(n)
					barW := slot * 0.52
					if barW < 2.0 {
						barW = 2.0
					}
					if barW > 3.6 {
						barW = 3.6
					}
					radius := barW / 2
					maxH := r.H - 4
					for i, lvl := range levels {
						if lvl < 0.12 {
							lvl = 0.12
						}
						if lvl > 1.0 {
							lvl = 1.0
						}
						h := float32(4.0) + lvl*(maxH-4.0)
						x := r.X + float32(i)*slot + (slot-barW)/2
						y := r.Y + (r.H-h)/2
						// Subtle fade from older (left) to newest live sample (right).
						recency := float32(i+1) / float32(n)
						alpha := float32(0.32) + 0.68*recency
						barColor := s.LightDark(
							s.RGBA(255, 59, 48, alpha),
							s.RGBA(255, 69, 58, alpha),
						)
						p.Fill(ui.Rect{X: x, Y: y, W: barW, H: h}, barColor, radius)
					}
				})
			ui.Effect(func() {
				_ = mgr.State.RecordingLevels.Get()
				liveWfEl.Repaint()
			})

			ui.Text("正在录音").Style(s.Of(
				s.FontSize(11),
				s.TextColor(s.Palette.TextMuted),
				s.NoShrink(true),
			))
		})

	// Right circular Apple Blue Liquid Glass Send Voice button.
	ui.ButtonBase().
		Label("发送语音").
		Tooltip("结束录音并发送语音消息").
		Material(glassMatAccentBtn).
		Style(styleComposerSendCircleBtn).
		OnClick(func() {
			mgr.FinishAndSendVoiceRecording()
		}).
		Children(func() {
			ui.Icon(svgSendPlane).Style(s.Size(19, 19))
		})
}

func formatVoiceSeconds(sec float64) string {
	if sec < 0 || math.IsNaN(sec) || math.IsInf(sec, 0) {
		sec = 0
	}
	return formatClock(time.Duration(math.Round(sec)) * time.Second)
}

func formatVoiceRecordClock(sec float64) string {
	if sec < 0 || math.IsNaN(sec) || math.IsInf(sec, 0) {
		sec = 0
	}
	tenths := int(math.Floor(sec * 10))
	totalSec := tenths / 10
	frac := tenths % 10
	return fmt.Sprintf("%d:%02d.%d", totalSec/60, totalSec%60, frac)
}

func formatVoiceSpeed(speed float64) string {
	switch {
	case math.Abs(speed-1.5) < 0.05:
		return "1.5x"
	case math.Abs(speed-2.0) < 0.05:
		return "2x"
	default:
		return "1x"
	}
}
