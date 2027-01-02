package tgview

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/mediax"
)

var (
	svgPaperclip    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M15.8 9.2l-6.6 6.6a3.8 3.8 0 0 1-5.4-5.4l7.2-7.2a2.5 2.5 0 0 1 3.5 3.5l-7 7a1.2 1.2 0 0 1-1.7-1.7l6.2-6.2"/></svg>`))
	svgFileDoc      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M5.5 2.5h6l4 4v11a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1v-14a1 1 0 0 1 1-1z"/><path d="M11.5 2.5v4h4"/></svg>`))
	svgPhoto        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="3.5" width="15" height="13" rx="2"/><circle cx="7" cy="8" r="1.4"/><path d="M17.5 13l-4-4-6.5 6.5"/></svg>`))
	svgVideoFilm    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="4" width="11.5" height="12" rx="2"/><path d="M14 8.2l3.8-2.2v8L14 11.8"/></svg>`))
	svgPlayTriangle = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M8 5.6v12.8c0 .8.85 1.3 1.54.9l10.2-6.4a1.05 1.05 0 0 0 0-1.8L9.54 4.7C8.85 4.3 8 4.8 8 5.6z"/></svg>`))
	svgPauseBars    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><rect x="6" y="5" width="4.2" height="14" rx="1.2"/><rect x="13.8" y="5" width="4.2" height="14" rx="1.2"/></svg>`))
	svgVolumeOn     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M18.8 5.5a9.2 9.2 0 0 1 0 13"/></svg>`))
	svgVolumeMute   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><line x1="22" y1="9" x2="16" y2="15"/><line x1="16" y1="9" x2="22" y2="15"/></svg>`))
)

var (
	colorMediaGlassBadge = s.RGBA(12, 18, 28, 0.72)
	colorMediaPlayCircle = s.RGBA(12, 18, 28, 0.76)
	colorMediaPlayHover  = s.RGBA(42, 171, 238, 0.90)
	colorMediaStageBg    = s.Hex("#0B111A")
)

type lightboxStageKey struct {
	Kind domain.MediaKind
	Path string
}

// mediaBubbleContent renders photo previews, WebP/WebM stickers, video preview cards (with poster & play overlay),
// voice bubbles, and document attachment cards with live progress bars.
func mediaBubbleContent(mgr *app.AccountManager, msg domain.Message) {
	if msg.Media == nil {
		return
	}
	switch {
	case msg.Media.Kind == domain.MediaSticker:
		renderStickerBubble(mgr, msg)
	case msg.Media.Kind == domain.MediaPhoto:
		renderPhotoBubble(mgr, msg)
	case msg.Media.Kind == domain.MediaVideo:
		renderVideoBubble(mgr, msg)
	case msg.Media.Kind == domain.MediaVoice:
		renderVoiceBubble(mgr, msg)
	case msg.Media.IsPreviewableImage():
		renderPhotoBubble(mgr, msg)
	case msg.Media.IsPreviewableVideo():
		renderVideoBubble(mgr, msg)
	default:
		renderDocumentBubble(mgr, msg)
	}
}

func renderPhotoBubble(mgr *app.AccountManager, msg domain.Message) {
	media := *msg.Media

	// Lazily ensure full image downloads automatically for every visible photo without requiring a button click.
	if media.LocalPath == "" && media.Error == "" {
		mgr.EnsureMediaPreview(msg)
	}

	type photoBmpKey struct {
		bmp       *ui.Bitmap
		usingFull bool
	}

	ui.DynamicOn(func() photoBmpKey {
		_ = mgr.State.BitmapVersion.Get()
		if media.LocalPath != "" {
			if b := mgr.LoadBitmapAsync(media.LocalPath, 480); b != nil {
				return photoBmpKey{bmp: b, usingFull: true}
			}
		}
		if media.ThumbLocalPath != "" {
			if b := mgr.LoadBitmapAsync(media.ThumbLocalPath, 480); b != nil {
				return photoBmpKey{bmp: b, usingFull: false}
			}
		}
		return photoBmpKey{}
	}, func(st photoBmpKey) {
		bmp, usingFull := st.bmp, st.usingFull
		if bmp != nil {
			bw, bh := bmp.Size()
			if !usingFull && media.Width > 0 && media.Height > 0 {
				bw, bh = media.Width, media.Height
			}
			if bw <= 0 || bh <= 0 {
				bw, bh = media.Width, media.Height
			}
			dw, dh := fitMediaPreviewSize(bw, bh, 300, 185, 260, 165)
			badge := formatPhotoBadge(media, bw, bh)
			if usingFull && media.IsWebP() && mediax.IsAnimatedWebPFile(media.LocalPath) {
				if badge != "" {
					badge = "WebP 动图 · " + badge
				} else {
					badge = "WebP 动图"
				}
			}

			ui.ButtonBase().
				Label("预览图片 " + media.FileName).
				Tooltip("点击打开图片预览").
				Style(s.Of(
					s.Width(dw),
					s.Height(dh),
					s.Radius(12),
					s.Overflow(s.Clip),
					s.Background(colorMediaStageBg),
				)).
				OnClick(func() {
					mgr.OpenMediaLightbox(msg)
				}).
				Children(func() {
					ui.Image(bmp).
						Fit(ui.Cover).
						Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))

					if badge != "" {
						ui.Row().Style(s.Of(
							s.Position(s.Absolute),
							s.Top(8),
							s.Left(8),
							s.Padding(3, 8),
							s.Radius(10),
							s.Background(colorMediaGlassBadge),
						)).Children(func() {
							ui.Text(badge).Style(s.Of(
								s.FontSize(10),
								s.FontWeight(s.Semibold),
								s.TextColor(s.Hex("#F8FAFC")),
							))
						})
					}

					if !usingFull || media.Downloading {
						ui.Row().Style(s.Of(
							s.Position(s.Absolute),
							s.Right(8),
							s.Top(8),
							s.Padding(3, 8),
							s.Radius(10),
							s.Background(colorMediaGlassBadge),
						)).Children(func() {
							pct := int(math.Round(media.Progress * 100))
							label := "加载原图中…"
							if pct > 0 && pct < 100 {
								label = fmt.Sprintf("加载中 %d%%", pct)
							}
							ui.Text(label).Style(s.Of(
								s.FontSize(10),
								s.FontWeight(s.Semibold),
								s.TextColor(s.Hex("#F8FAFC")),
							))
						})
						ui.Box().Style(s.Of(
							s.Position(s.Absolute),
							s.Left(10),
							s.Right(10),
							s.Bottom(10),
						)).Children(func() {
							prog := media.Progress
							if prog <= 0 {
								prog = 0.12
							}
							ui.ProgressBar(prog).Style(s.Of(s.Width(s.Fill), s.Height(5), s.TextColor(colorBrand)))
						})
					}
				})
			if media.Error != "" {
				ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(8))).Children(func() {
					ui.Text("传输失败：" + media.Error).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.Danger)))
					ui.Button("重试加载").OnClick(func() {
						mgr.RetryMediaPreview(msg)
					})
				})
			}
			return
		}

		// Automatic loading placeholder before thumbnail/full photo arrives (no manual "预览图片" gate needed).
		dw, dh := fitMediaPreviewSize(media.Width, media.Height, 300, 185, 240, 148)
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.ButtonBase().
				Label("加载图片 " + media.FileName).
				Tooltip("正在自动加载图片，点击可打开预览").
				Style(s.Of(
					s.Width(dw),
					s.Height(dh),
					s.Padding(12),
					s.Radius(12),
					s.Background(colorCodeBg),
					s.BorderColor(colorCodeBorder),
					s.BorderWidth(1),
					s.Align(s.Center),
					s.Justify(s.Center),
				)).
				OnClick(func() {
					if media.Error != "" {
						mgr.RetryMediaPreview(msg)
						return
					}
					mgr.OpenMediaLightbox(msg)
				}).
				Children(func() {
					ui.Column().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
						ui.Icon(svgPhoto).Style(s.Of(s.Size(24, 24), s.TextColor(colorBrand)))
						statusText := "正在加载图片…"
						if media.Error != "" {
							statusText = "图片加载失败"
						} else if pct := int(math.Round(media.Progress * 100)); pct > 0 && pct < 100 {
							statusText = fmt.Sprintf("正在加载图片… %d%%", pct)
						}
						ui.Text(statusText).Style(s.Of(s.FontSize(12), s.FontWeight(s.Semibold)))
						if media.SizeBytes > 0 {
							ui.Text(formatByteSize(media.SizeBytes)).Style(s.Of(s.FontSize(11), s.TextColor(colorBubbleMuted)))
						}
						if media.Error == "" {
							prog := media.Progress
							if prog <= 0 {
								prog = 0.15
							}
							ui.ProgressBar(prog).Style(s.Of(s.Width(s.Fill), s.Height(5), s.TextColor(colorBrand)))
						}
					})
				})
			if media.Error != "" {
				ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(8))).Children(func() {
					ui.Text("下载失败：" + media.Error).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.Danger)))
					ui.Button("重试加载").OnClick(func() {
						mgr.RetryMediaPreview(msg)
					})
				})
			}
		})
	})
}

// renderStickerBubble renders static WebP/PNG stickers and animated WebM/WebP stickers inline
// with transparent canvas support and click-to-lightbox preview.
func renderStickerBubble(mgr *app.AccountManager, msg domain.Message) {
	media := *msg.Media
	if media.Error == "" && (media.LocalPath == "" || media.ThumbLocalPath == "") {
		mgr.EnsureMediaPreview(msg)
	}

	// Try live looped inline playback for downloaded WebM video stickers and animated WebP stickers.
	if media.LocalPath != "" && (media.IsVideoSticker() || (media.IsWebP() && mediax.IsAnimatedWebPFile(media.LocalPath))) {
		if player, err := openStickerInlinePlayer(media.LocalPath); err == nil && player != nil {
			ui.OnCleanup(func() {
				player.Close()
			})
			dw, dh := fitStickerPreviewSize(media.Width, media.Height, 184, 184)
			ui.ButtonBase().
				Label("预览贴纸 " + media.FileName).
				Tooltip("点击打开贴纸预览").
				Style(s.Of(
					s.Width(dw),
					s.Height(dh),
					s.Radius(12),
					s.Overflow(s.Clip),
					s.Align(s.Center),
					s.Justify(s.Center),
				)).
				OnClick(func() {
					mgr.OpenMediaLightbox(msg)
				}).
				Children(func() {
					ui.Video(player).
						Fit(ui.Contain).
						Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
				})
			return
		}
	}

	ui.DynamicOn(func() *ui.Bitmap {
		_ = mgr.State.BitmapVersion.Get()
		if media.LocalPath != "" && !media.IsTGS() {
			if b := mgr.LoadBitmapAsync(media.LocalPath, 384); b != nil {
				return b
			}
		}
		if media.ThumbLocalPath != "" {
			if b := mgr.LoadBitmapAsync(media.ThumbLocalPath, 384); b != nil {
				return b
			}
		}
		return nil
	}, func(bmp *ui.Bitmap) {
		w, h := media.Width, media.Height
		if (w <= 0 || h <= 0) && bmp != nil {
			w, h = bmp.Size()
		}
		dw, dh := fitStickerPreviewSize(w, h, 184, 184)

		if bmp != nil {
			ui.ButtonBase().
				Label("预览贴纸 " + media.FileName).
				Tooltip("点击打开贴纸预览").
				Style(s.Of(
					s.Width(dw),
					s.Height(dh),
					s.Radius(12),
					s.Overflow(s.Clip),
					s.Align(s.Center),
					s.Justify(s.Center),
				)).
				OnClick(func() {
					mgr.OpenMediaLightbox(msg)
				}).
				Children(func() {
					ui.Image(bmp).
						Fit(ui.Contain).
						Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
				})
			return
		}

		// Clean loading placeholder while sticker downloads automatically.
		ui.Column().Style(s.Of(
			s.Width(148),
			s.Height(148),
			s.Padding(12),
			s.Radius(14),
			s.Background(colorCodeBg),
			s.BorderColor(colorCodeBorder),
			s.BorderWidth(1),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Gap(8),
		)).Children(func() {
			ui.Icon(svgPhoto).Style(s.Of(s.Size(24, 24), s.TextColor(colorBrand)))
			label := "正在加载贴纸…"
			if media.IsTGS() {
				label = "动态贴纸 (.tgs)"
			} else if media.Error != "" {
				label = "贴纸加载失败"
			}
			ui.Text(label).Style(s.Of(s.FontSize(11), s.TextColor(colorBubbleMuted)))
			if media.Error != "" {
				ui.Button("重试加载").OnClick(func() {
					mgr.RetryMediaPreview(msg)
				})
			}
		})
	})
}

func openStickerInlinePlayer(path string) (*ui.VideoPlayer, error) {
	if mediax.IsWebMFile(path) {
		dec, err := mediax.NewWebMDecoder(path)
		if err != nil {
			return nil, err
		}
		p, err := ui.NewVideoPlayer(dec)
		if err != nil {
			if c, ok := dec.(interface{ Close() error }); ok {
				_ = c.Close()
			}
			return nil, err
		}
		return p.SetLoop(true).SetMuted(true), nil
	}
	if mediax.IsAnimatedWebPFile(path) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		dec, err := mediax.NewAnimatedWebPDecoder(raw)
		if err != nil {
			return nil, err
		}
		p, err := ui.NewVideoPlayer(dec)
		if err != nil {
			return nil, err
		}
		return p.SetLoop(true).SetMuted(true), nil
	}
	return nil, fmt.Errorf("not an inline sticker animation")
}

func renderVideoBubble(mgr *app.AccountManager, msg domain.Message) {
	media := *msg.Media
	if (media.ThumbLocalPath == "" || strings.Contains(filepath.Base(media.ThumbLocalPath), "_stripped")) && media.Error == "" {
		mgr.EnsureMediaPreview(msg)
	}
	dw, dh := fitMediaPreviewSize(media.Width, media.Height, 300, 185, 288, 162)
	topBadge := formatVideoBadge(media)

	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.ButtonBase().
			Label("预览视频 " + media.FileName).
			Tooltip("点击播放视频预览").
			Style(s.Of(
				s.Width(dw),
				s.Height(dh),
				s.Radius(12),
				s.Overflow(s.Clip),
				s.Background(colorMediaStageBg),
			)).
			OnClick(func() {
				mgr.OpenMediaLightbox(msg)
			}).
			Children(func() {
				// Poster thumbnail backdrop or dark cinema placeholder (decoded asynchronously).
				ui.DynamicOn(func() *ui.Bitmap {
					_ = mgr.State.BitmapVersion.Get()
					if media.ThumbLocalPath != "" {
						if b := mgr.LoadBitmapAsync(media.ThumbLocalPath, 480); b != nil {
							return b
						}
					}
					if media.LocalPath != "" && (media.IsWebM() || media.IsWebP()) {
						if b := mgr.LoadBitmapAsync(media.LocalPath, 480); b != nil {
							return b
						}
					}
					return nil
				}, func(thumbBmp *ui.Bitmap) {
					if thumbBmp != nil {
						ui.Image(thumbBmp).
							Fit(ui.Cover).
							Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
					} else {
						ui.Box().Style(s.Of(
							s.Width(s.Fill),
							s.Height(s.Fill),
							s.Background(s.Hex("#132033")),
						))
					}
				})

				// Top-left duration + file size pill.
				ui.Row().Style(s.Of(
					s.Position(s.Absolute),
					s.Top(8),
					s.Left(8),
					s.Padding(3, 8),
					s.Radius(10),
					s.Background(colorMediaGlassBadge),
					s.Align(s.Center),
					s.Gap(5),
				)).Children(func() {
					ui.Icon(svgVideoFilm).Style(s.Of(s.Size(12, 12), s.TextColor(s.Hex("#E2E8F0"))))
					ui.Text(topBadge).Style(s.Of(
						s.FontSize(10),
						s.FontWeight(s.Semibold),
						s.TextColor(s.Hex("#F8FAFC")),
					))
				})

				// Centered Clear Liquid Glass Play button / download percentage indicator.
				ui.Box().Style(s.Of(
					s.Position(s.Absolute),
					s.Top(0),
					s.Left(0),
					s.Right(0),
					s.Bottom(0),
					s.Align(s.Center),
					s.Justify(s.Center),
				)).Children(func() {
					ui.Box().
						Material(glassMatMediaClear).
						Style(s.Of(
							s.Size(52, 52),
							s.Radius(26),
							s.BorderColor(s.RGBA(255, 255, 255, 0.42)),
							s.BorderWidth(1.2),
							s.Align(s.Center),
							s.Justify(s.Center),
							shadowGlassControl,
							s.Hover(s.Background(colorMediaPlayHover)),
						)).Children(func() {
						if media.Downloading {
							pct := int(math.Round(media.Progress * 100))
							ui.Text(fmt.Sprintf("%d%%", pct)).Style(s.Of(
								s.FontSize(12),
								s.FontWeight(s.Bold),
								s.TextColor(s.Hex("#FFFFFF")),
							))
						} else {
							ui.Icon(svgPlayTriangle).Style(s.Of(
								s.Size(22, 22),
								s.TextColor(s.Hex("#FFFFFF")),
							))
						}
					})
				})

				// Bottom progress overlay or subtle filename pill.
				if media.Downloading {
					ui.Box().Style(s.Of(
						s.Position(s.Absolute),
						s.Left(10),
						s.Right(10),
						s.Bottom(10),
					)).Children(func() {
						ui.ProgressBar(media.Progress).Style(s.Of(s.Width(s.Fill), s.Height(5), s.TextColor(colorBrand)))
					})
				} else if media.FileName != "" {
					ui.Row().Style(s.Of(
						s.Position(s.Absolute),
						s.Left(8),
						s.Right(8),
						s.Bottom(8),
						s.Justify(s.End),
					)).Children(func() {
						ui.Row().Style(s.Of(
							s.Padding(2, 8),
							s.Radius(9),
							s.Background(colorMediaGlassBadge),
							s.MaxWidth(dw-20),
						)).Children(func() {
							ui.Text(media.FileName).Style(s.Of(
								s.FontSize(10),
								s.TextColor(s.Hex("#E2E8F0")),
								s.SingleLine(true),
								s.Ellipsis("…"),
							))
						})
					})
				}
			})

		if media.Error != "" {
			ui.Text("视频加载失败：" + media.Error).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.Danger)))
		}
	})
}

func renderDocumentBubble(mgr *app.AccountManager, msg domain.Message) {
	media := *msg.Media
	savedPath := media.SavedPath
	if savedPath != "" {
		if info, err := os.Stat(savedPath); err != nil || info.IsDir() {
			savedPath = ""
		}
	}
	openPath := savedPath
	if openPath == "" {
		openPath = media.LocalPath
	}

	ui.Column().Style(s.Of(
		s.Width(300),
		s.Padding(10, 12),
		s.Radius(12),
		s.Background(colorCodeBg),
		s.BorderColor(colorCodeBorder),
		s.BorderWidth(1),
		s.Gap(8),
	)).Children(func() {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(10))).Children(func() {
			ui.Box().Style(s.Of(
				s.Size(38, 38),
				s.NoShrink(true),
				s.Radius(10),
				s.Background(colorBrand),
				s.Align(s.Center),
				s.Justify(s.Center),
			)).Children(func() {
				ui.Icon(svgFileDoc).Style(s.Of(s.Size(18, 18), s.TextColor(s.Hex("#FFFFFF"))))
			})

			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				name := media.FileName
				if name == "" {
					name = "附件文件"
				}
				ui.Text(name).Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.SingleLine(true), s.Ellipsis("…")))
				meta := formatByteSize(media.SizeBytes)
				if !media.Downloading {
					if savedPath != "" {
						meta += " · 已保存到下载文件夹"
					} else if media.LocalPath != "" {
						meta += " · 已缓存"
					}
				}
				ui.Text(meta).Style(s.Of(s.FontSize(11), s.TextColor(colorBubbleMuted)))
			})
		})

		if media.Downloading {
			ui.ProgressBar(media.Progress).Style(s.Of(s.Width(s.Fill), s.Height(5), s.TextColor(colorBrand)))
		} else if openPath != "" {
			targetPath := openPath
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
				ui.Button("打开文件").OnClick(func() {
					_ = mygo.Shell.OpenPath(targetPath)
				})
				ui.Button("定位文件").OnClick(func() {
					_ = mygo.Shell.RevealItem(targetPath)
				})
				if savedPath == "" {
					ui.Button("保存到下载").OnClick(func() {
						mgr.DownloadFileToDownloads(msg)
					})
				}
			})
		} else {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.End))).Children(func() {
				ui.Button("下载文件").OnClick(func() {
					mgr.DownloadFileToDownloads(msg)
				})
			})
		}

		if media.Error != "" {
			ui.Text("传输失败：" + media.Error).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.Danger)))
		}
	})
}

// imageLightboxDialog displays a unified full-size Image Preview (with zoom & gallery nav)
// and native GPU-accelerated Video Preview Player inside an Apple Liquid Glass sheet.
func imageLightboxDialog(mgr *app.AccountManager) {
	ui.Dialog(mgr.State.LightboxOpen, func(panel ui.Element) {
		zoom := ui.NewSignal(1.0)
		ui.Watch(mgr.State.LightboxPath.Get, func(_, _ string) {
			zoom.Set(1.0)
		})

		panel.
			Material(glassMatPopover).
			Style(s.Of(
				s.Width(860),
				s.MaxWidth(920),
				s.Padding(18),
				s.Radius(18),
				s.BorderColor(colorPopoverBorder),
				s.BorderWidth(1),
				shadowFloatingPanel,
				s.Gap(12),
			))

		// Top toolbar: title, gallery nav, zoom controls (for images), save to Downloads, external open, close.
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
				ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(8))).Children(func() {
					ui.Text(func() string {
						if mgr.State.LightboxKind.Get() == domain.MediaVideo {
							return "视频预览"
						}
						return "图片预览"
					}).Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold)))

					ui.Text(func() string {
						idx, total := mgr.LightboxGalleryInfo()
						if total > 1 && idx > 0 {
							return fmt.Sprintf("%d / %d", idx, total)
						}
						return ""
					}).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
				})

				ui.Show(func() bool {
					return mgr.State.LightboxTitle.Get() != ""
				}, func() {
					ui.Text(mgr.State.LightboxTitle).Style(s.Of(
						s.FontSize(11),
						s.TextColor(s.Palette.TextMuted),
						s.SingleLine(true),
						s.Ellipsis("…"),
					))
				})
			})

			// Previous / Next gallery navigation when the conversation has multiple images/videos.
			ui.Show(func() bool {
				_, total := mgr.LightboxGalleryInfo()
				return total > 1
			}, func() {
				ui.Button("◀ 上一项").
					Label("上一项媒体").
					Disabled(func() bool {
						idx, _ := mgr.LightboxGalleryInfo()
						return idx <= 1
					}).
					OnClick(func() {
						mgr.NavigateLightbox(-1)
					})
				ui.Button("下一项 ▶").
					Label("下一项媒体").
					Disabled(func() bool {
						idx, total := mgr.LightboxGalleryInfo()
						return idx <= 0 || idx >= total
					}).
					OnClick(func() {
						mgr.NavigateLightbox(1)
					})
			})

			// Image-specific zoom controls (for static images).
			ui.Show(func() bool {
				p := mgr.State.LightboxPath.Get()
				return mgr.State.LightboxKind.Get() == domain.MediaPhoto && p != "" && !mediax.IsWebMFile(p) && !mediax.IsAnimatedWebPFile(p)
			}, func() {
				ui.Button("-").Label("缩小图片").OnClick(func() {
					zoom.Update(func(v float64) float64 {
						if v <= 0.5 {
							return 0.5
						}
						return math.Round((v-0.25)*100) / 100
					})
				})
				ui.Button(func() string {
					return fmt.Sprintf("%d%%", int(math.Round(zoom.Get()*100)))
				}).Label("重置图片缩放").OnClick(func() {
					zoom.Set(1.0)
				})
				ui.Button("+").Label("放大图片").OnClick(func() {
					zoom.Update(func(v float64) float64 {
						if v >= 3.0 {
							return 3.0
						}
						return math.Round((v+0.25)*100) / 100
					})
				})
			})

			// Streaming cache progress pill when playing a video progressively ("边下边播").
			ui.Show(func() bool {
				return mgr.State.LightboxStreamURL.Get() != "" && mgr.State.LightboxDownloading.Get()
			}, func() {
				ui.Text(func() string {
					pct := int(math.Round(mgr.State.LightboxProgress.Get() * 100))
					return fmt.Sprintf("边下边播 · 已缓存 %d%%", pct)
				}).Label("边下边播缓冲状态").Style(s.Of(
					s.FontSize(11),
					s.FontWeight(s.Semibold),
					s.TextColor(colorBrand),
					s.Padding(4, 10),
					s.Radius(10),
					s.Background(colorInlinePrimaryBg),
					s.NoShrink(true),
				))
			})

			ui.Show(func() bool {
				return mgr.State.LightboxPath.Get() != "" || mgr.State.LightboxStreamURL.Get() != ""
			}, func() {
				ui.Button("保存到下载").
					Label("保存到下载文件夹").
					OnClick(func() {
						mgr.SaveLightboxMediaToDownloads()
					})
			})

			ui.Show(func() bool {
				return mgr.State.LightboxPath.Get() != ""
			}, func() {
				ui.Button(func() string {
					if mgr.State.LightboxKind.Get() == domain.MediaVideo {
						return "外部播放"
					}
					return "打开原图"
				}).OnClick(func() {
					if p := mgr.LightboxRevealPath(); p != "" {
						_ = mygo.Shell.OpenPath(p)
					}
				})
				ui.Button("定位文件").OnClick(func() {
					if p := mgr.LightboxRevealPath(); p != "" {
						_ = mygo.Shell.RevealItem(p)
					}
				})
			})

			ui.Button("关闭").
				Label(func() string {
					if mgr.State.LightboxKind.Get() == domain.MediaVideo {
						return "关闭视频预览"
					}
					return "关闭图片预览"
				}).
				OnClick(func() {
					mgr.CloseLightbox()
				})
		})

		// Main preview stage: prefer LightboxStreamURL while streaming so background caching hitting 100%
		// (setting LightboxPath) never destroys or restarts the active video player back to 0:00.
		stageKey := func() lightboxStageKey {
			source := mgr.State.LightboxStreamURL.Get()
			if source == "" {
				source = mgr.State.LightboxPath.Get()
			}
			return lightboxStageKey{
				Kind: mgr.State.LightboxKind.Get(),
				Path: source,
			}
		}

		ui.DynamicOn(stageKey, func(st lightboxStageKey) {
			if st.Path == "" {
				renderLightboxLoadingStage(mgr)
				return
			}
			if st.Kind == domain.MediaVideo || mediax.IsWebMFile(st.Path) || mediax.IsAnimatedWebPFile(st.Path) {
				renderLightboxVideoStage(mgr, st.Path)
				return
			}
			renderLightboxImageStage(mgr, st.Path, zoom)
		})

		ui.Show(func() bool {
			return mgr.State.LightboxCaption.Get() != ""
		}, func() {
			ui.Text(mgr.State.LightboxCaption).Style(s.Of(
				s.FontSize(13),
				s.TextColor(s.Palette.TextMuted),
			))
		})
	})
}

func renderLightboxLoadingStage(mgr *app.AccountManager) {
	ui.Box().Style(s.Of(
		s.Width(s.Fill),
		s.Height(420),
		s.Radius(12),
		s.Overflow(s.Clip),
		s.Background(colorMediaStageBg),
		s.Align(s.Center),
		s.Justify(s.Center),
	)).Children(func() {
		if thumb := mgr.State.LightboxThumbPath.Peek(); thumb != "" {
			if bmp, err := mgr.LoadBitmap(thumb, 800); err == nil && bmp != nil {
				ui.Image(bmp).
					Fit(ui.Contain).
					Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Opacity(0.45)))
			}
		}
		ui.Column().Style(s.Of(
			s.Position(s.Absolute),
			s.Width(320),
			s.Padding(16),
			s.Radius(12),
			s.Background(colorMediaGlassBadge),
			s.Align(s.Center),
			s.Gap(10),
		)).Children(func() {
			ui.Text(func() string {
				if errText := mgr.State.LightboxError.Get(); errText != "" {
					return "下载失败：" + errText
				}
				if mgr.State.LightboxKind.Get() == domain.MediaVideo {
					return fmt.Sprintf("正在下载视频… %d%%", int(math.Round(mgr.State.LightboxProgress.Get()*100)))
				}
				return fmt.Sprintf("正在加载图片… %d%%", int(math.Round(mgr.State.LightboxProgress.Get()*100)))
			}).Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#F8FAFC"))))

			ui.Show(mgr.State.LightboxDownloading, func() {
				ui.ProgressBar(mgr.State.LightboxProgress).Style(s.Of(s.Width(s.Fill), s.Height(6), s.TextColor(colorBrand)))
			})
		})
	})
}

func renderLightboxImageStage(mgr *app.AccountManager, path string, zoom *ui.Signal[float64]) {
	bmp, err := mgr.LoadBitmap(path, 1600)
	if err != nil || bmp == nil {
		ui.Box().Style(s.Of(
			s.Width(s.Fill),
			s.Height(300),
			s.Radius(12),
			s.Background(colorMediaStageBg),
			s.Align(s.Center),
			s.Justify(s.Center),
		)).Children(func() {
			ui.Text("无法解码图片：" + path).Style(s.TextColor(s.Palette.Danger))
		})
		return
	}

	bw, bh := bmp.Size()
	baseW, baseH := fitMediaPreviewSize(bw, bh, 800, 480, 640, 420)

	ui.Box().Style(s.Of(
		s.Width(s.Fill),
		s.Height(500),
		s.Radius(12),
		s.Background(colorMediaStageBg),
		s.Overflow(s.ScrollBoth),
		s.Align(s.Center),
		s.Justify(s.Center),
	)).Children(func() {
		ui.Image(bmp).
			Fit(ui.Contain).
			Label("大图预览画布").
			Style(s.Of(
				s.Radius(8),
				s.Dynamic(func() s.Attr {
					z := float32(zoom.Get())
					return s.Of(s.Width(baseW*z), s.Height(baseH*z))
				}),
			))
	})
}

func renderLightboxVideoStage(mgr *app.AccountManager, path string) {
	isStream := strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://")
	player, err := openMediaVideoPlayer(path)
	if err != nil || player == nil {
		// Graceful fallback (e.g. Linux environment without GStreamer): show poster, background cache progress, and system open button.
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Height(420),
			s.Radius(12),
			s.Background(colorMediaStageBg),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Gap(12),
			s.Padding(16),
		)).Children(func() {
			if thumb := mgr.State.LightboxThumbPath.Peek(); thumb != "" {
				if bmp, berr := mgr.LoadBitmap(thumb, 720); berr == nil && bmp != nil {
					ui.Image(bmp).Fit(ui.Contain).Style(s.Of(s.MaxWidth(640), s.MaxHeight(240), s.Radius(10)))
				}
			}
			ui.Text(func() string {
				if isStream && mgr.State.LightboxPath.Get() == "" {
					pct := int(math.Round(mgr.State.LightboxProgress.Get() * 100))
					return fmt.Sprintf("当前系统不支持内嵌流式解码，正在后台缓存视频… %d%%", pct)
				}
				msg := "当前系统不支持内嵌解码此视频格式，可使用系统播放器打开"
				if err != nil {
					msg = fmt.Sprintf("%s（%v）", msg, err)
				}
				return msg
			}).Style(s.Of(s.FontSize(12), s.TextColor(s.Hex("#CBD5E1"))))
			ui.Show(func() bool {
				return isStream && mgr.State.LightboxPath.Get() == "" && mgr.State.LightboxDownloading.Get()
			}, func() {
				ui.ProgressBar(mgr.State.LightboxProgress).Style(s.Of(s.Width(280), s.Height(6), s.TextColor(colorBrand)))
			})
			ui.Show(func() bool {
				return !isStream || mgr.State.LightboxPath.Get() != ""
			}, func() {
				ui.PrimaryButton("用系统播放器打开").OnClick(func() {
					openTarget := path
					if isStream {
						openTarget = mgr.State.LightboxPath.Peek()
					}
					if openTarget != "" {
						_ = mygo.Shell.OpenPath(openTarget)
					}
				})
			})
		})
		return
	}

	// Ensure GPU textures & audio streams stop immediately when modal closes or switches video.
	ui.OnCleanup(func() {
		player.Close()
	})

	muted := ui.NewSignal(player.Muted())
	looping := ui.NewSignal(player.Loop())
	rate := ui.NewSignal(1.0)
	seekPos := ui.NewSignal(0.0)

	ui.Watch(func() float64 {
		return player.Position().Seconds()
	}, func(v, _ float64) {
		seekPos.Set(v)
	})
	ui.Watch(seekPos.Get, func(v, _ float64) {
		if math.Abs(v-player.Position().Seconds()) > 0.35 {
			player.Seek(time.Duration(v * float64(time.Second)))
		}
	})

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
		// GPU-rendered video canvas.
		ui.Box().Style(s.Of(
			s.Width(s.Fill),
			s.Height(440),
			s.Radius(12),
			s.Overflow(s.Clip),
			s.Background(colorMediaStageBg),
			s.Align(s.Center),
			s.Justify(s.Center),
		)).Children(func() {
			ui.Video(player).
				Fit(ui.Contain).
				Label("视频播放器画面").
				Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))

			ui.Text(func() string {
				switch perr := player.Err(); {
				case perr != nil:
					return "播放错误：" + perr.Error()
				case !player.Ready() || player.Buffering():
					return "正在缓冲视频…"
				default:
					return ""
				}
			}).Style(s.Of(
				s.Position(s.Absolute),
				s.FontSize(13),
				s.FontWeight(s.Semibold),
				s.TextColor(s.Hex("#F8FAFC")),
			))
		})

		// Native playback controls bar: Play/Pause, Seek Slider, Time, Mute, Loop, Speed.
		ui.Row().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(8, 12),
			s.Radius(10),
			s.Background(colorCodeBg),
			s.BorderColor(colorCodeBorder),
			s.BorderWidth(1),
			s.Align(s.Center),
			s.Gap(10),
		)).Children(func() {
			ui.ButtonBase().
				Label("播放暂停视频").
				Tooltip(func() string {
					if player.IsPlaying() {
						return "暂停"
					}
					return "播放"
				}).
				Style(s.Of(
					s.Size(34, 34),
					s.NoShrink(true),
					s.Radius(17),
					s.Background(colorBrand),
					s.TextColor(s.Hex("#FFFFFF")),
					s.Align(s.Center),
					s.Justify(s.Center),
				)).
				OnClick(func() {
					if player.Playing() {
						player.Pause()
					} else {
						if player.Ended() {
							player.Seek(0)
						}
						player.Play()
					}
				}).
				Children(func() {
					ui.Icon(func() *ui.SVG {
						if player.IsPlaying() {
							return svgPauseBars
						}
						return svgPlayTriangle
					}).Style(s.Size(16, 16))
				})

			ui.Dynamic(func() {
				dur := player.Duration().Seconds()
				if dur <= 0 {
					dur = mgr.State.LightboxDuration.Peek()
				}
				if dur <= 0 {
					dur = 0.001
				}
				ui.Slider(seekPos, 0, dur).
					Label("视频进度条").
					Style(s.Grow(1))
			})

			ui.Text(func() string {
				dur := player.Duration()
				if dur <= 0 {
					dur = time.Duration(mgr.State.LightboxDuration.Get() * float64(time.Second))
				}
				return formatClock(player.Position()) + " / " + formatClock(dur)
			}).Style(s.Of(
				s.Font("monospace"),
				s.FontSize(12),
				s.TextColor(colorBubbleMuted),
				s.NoShrink(true),
			))

			ui.ButtonBase().
				Label("视频静音").
				Tooltip(func() string {
					if muted.Get() {
						return "取消静音"
					}
					return "静音"
				}).
				Style(s.Of(
					s.Size(32, 32),
					s.NoShrink(true),
					s.Radius(8),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Hover(s.Background(colorRowHover)),
				)).
				OnClick(func() {
					next := !muted.Peek()
					muted.Set(next)
					player.SetMuted(next)
				}).
				Children(func() {
					ui.Icon(func() *ui.SVG {
						if muted.Get() {
							return svgVolumeMute
						}
						return svgVolumeOn
					}).Style(s.Size(16, 16))
				})

			ui.Button(func() string {
				if looping.Get() {
					return "循环:开"
				}
				return "循环:关"
			}).Label("循环播放").OnClick(func() {
				next := !looping.Peek()
				looping.Set(next)
				player.SetLoop(next)
			})

			ui.Button(func() string {
				return fmt.Sprintf("%.1fx", rate.Get())
			}).Label("播放倍速").OnClick(func() {
				next := 1.0
				switch rate.Peek() {
				case 1.0:
					next = 1.5
				case 1.5:
					next = 2.0
				case 2.0:
					next = 0.5
				default:
					next = 1.0
				}
				rate.Set(next)
				player.SetRate(next)
			})
		})
	})
}

// openMediaVideoPlayer opens HTTP/HTTPS progressive streams via MyGo's native GPU media framework
// (video.OpenURL), opens GIF, APNG, animated WebP, and WebM (VP8/VP9 + alpha) clips with pure-Go
// decoders (working identically across Windows, macOS, and Linux without external codecs), and opens
// local MP4/MOV/MKV/AVI videos with MyGo's native GPU media framework.
func openMediaVideoPlayer(path string) (*ui.VideoPlayer, error) {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return video.OpenURL(path)
	}

	header := make([]byte, 16)
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	n, _ := f.Read(header)
	_ = f.Close()
	header = header[:n]

	ext := strings.ToLower(filepath.Ext(path))
	isGIF := bytes.HasPrefix(header, []byte("GIF87a")) || bytes.HasPrefix(header, []byte("GIF89a")) || ext == ".gif"
	if isGIF {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		dec, err := ui.NewGIFDecoder(data)
		if err != nil {
			return nil, err
		}
		p, err := ui.NewVideoPlayer(dec)
		if err != nil {
			return nil, err
		}
		return p.SetLoop(true), nil
	}

	if ext == ".apng" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		dec, err := ui.NewAPNGDecoder(data)
		if err != nil {
			return nil, err
		}
		p, err := ui.NewVideoPlayer(dec)
		if err != nil {
			return nil, err
		}
		return p.SetLoop(true), nil
	}

	if mediax.IsWebPBytes(header) || ext == ".webp" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if mediax.IsAnimatedWebP(data) {
			dec, err := mediax.NewAnimatedWebPDecoder(data)
			if err != nil {
				return nil, err
			}
			p, err := ui.NewVideoPlayer(dec)
			if err != nil {
				return nil, err
			}
			return p.SetLoop(true), nil
		}
	}

	if mediax.IsWebMBytes(header) || ext == ".webm" {
		dec, err := mediax.NewWebMDecoder(path)
		if err == nil && dec != nil {
			p, perr := ui.NewVideoPlayer(dec)
			if perr == nil {
				return p.SetLoop(true), nil
			}
			if c, ok := dec.(interface{ Close() error }); ok {
				_ = c.Close()
			}
		}
		// Fallback to system media framework if a WebM uses a non-VP8/VP9 codec (e.g., AV1).
		return video.Open(path)
	}

	return video.Open(path)
}

// pickAndAttachFile opens the OS native file chooser in a background goroutine and stages the selected file.
func pickAndAttachFile(mgr *app.AccountManager) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: "选择要发送的图片、视频或文件",
		})
		if err != nil || len(paths) == 0 {
			return
		}
		mgr.AttachFile(paths[0])
	}()
}

func fitStickerPreviewSize(w, h int, maxW, maxH float32) (float32, float32) {
	if w <= 0 || h <= 0 {
		return maxW, maxH
	}
	fw, fh := float32(w), float32(h)
	scale := min(maxW/fw, maxH/fh)
	if scale > 1.0 {
		scale = 1.0
	}
	dw := max(fw*scale, 88)
	dh := max(fh*scale, 88)
	return dw, dh
}

func fitMediaPreviewSize(w, h int, maxW, maxH, defaultW, defaultH float32) (float32, float32) {
	if w <= 0 || h <= 0 {
		return defaultW, defaultH
	}
	fw, fh := float32(w), float32(h)
	scale := float32(1.0)
	if fw > maxW {
		scale = min(scale, maxW/fw)
	}
	if fh > maxH {
		scale = min(scale, maxH/fh)
	}
	dw := fw * scale
	dh := fh * scale
	if dw < 140 {
		dw = 140
	}
	if dh < 100 {
		dh = 100
	}
	return dw, dh
}

func formatPhotoBadge(media domain.MediaAttachment, w, h int) string {
	parts := make([]string, 0, 2)
	if w > 0 && h > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d", w, h))
	}
	if media.SizeBytes > 0 {
		parts = append(parts, formatByteSize(media.SizeBytes))
	}
	return strings.Join(parts, " · ")
}

func formatVideoBadge(media domain.MediaAttachment) string {
	parts := make([]string, 0, 3)
	switch {
	case media.IsWebM() && media.Duration <= 0:
		parts = append(parts, "WebM")
	case media.Animated:
		parts = append(parts, "GIF")
	case media.Duration > 0:
		parts = append(parts, formatClock(time.Duration(media.Duration*float64(time.Second))))
	default:
		parts = append(parts, "视频")
	}
	if media.SizeBytes > 0 {
		parts = append(parts, formatByteSize(media.SizeBytes))
	}
	if media.LocalPath != "" && !media.Downloading {
		parts = append(parts, "已缓存")
	}
	return strings.Join(parts, " · ")
}

func formatClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Round(time.Second) / time.Second)
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, (sec%3600)/60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func formatByteSize(n int64) string {
	switch {
	case n <= 0:
		return "未知大小"
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
	}
}
