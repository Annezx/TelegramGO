package tgview

import (
	"fmt"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/domain"
)

var (
	svgPaperclip = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M15.8 9.2l-6.6 6.6a3.8 3.8 0 0 1-5.4-5.4l7.2-7.2a2.5 2.5 0 0 1 3.5 3.5l-7 7a1.2 1.2 0 0 1-1.7-1.7l6.2-6.2"/></svg>`))
	svgFileDoc   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M5.5 2.5h6l4 4v11a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1v-14a1 1 0 0 1 1-1z"/><path d="M11.5 2.5v4h4"/></svg>`))
	svgPhoto     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="3.5" width="15" height="13" rx="2"/><circle cx="7" cy="8" r="1.4"/><path d="M17.5 13l-4-4-6.5 6.5"/></svg>`))
)

// mediaBubbleContent renders photo previews (clickable to open lightbox) and file cards with progress bars.
func mediaBubbleContent(mgr *app.AccountManager, msg domain.Message) {
	if msg.Media == nil {
		return
	}
	media := *msg.Media

	if media.Kind == domain.MediaPhoto {
		if media.LocalPath != "" {
			if bmp, err := mgr.LoadBitmap(media.LocalPath, 420); err == nil && bmp != nil {
				ui.ButtonBase().
					Label("预览图片 " + media.FileName).
					Tooltip("点击查看大图").
					Style(s.Of(s.Radius(10), s.Overflow(s.Clip))).
					OnClick(func() {
						mgr.OpenLightbox(media.LocalPath, msg.Text)
					}).
					Children(func() {
						ui.Image(bmp).
							Fit(ui.Contain).
							Style(s.Of(
								s.MaxWidth(340),
								s.MaxHeight(240),
								s.Radius(10),
							))
					})
				if media.Downloading {
					ui.ProgressBar(media.Progress).Style(s.Of(s.Width(s.Fill), s.Height(4), s.TextColor(colorBrand)))
				}
				return
			}
		}

		// Photo placeholder / downloading state.
		ui.Column().Style(s.Of(
			s.Width(280),
			s.Padding(12),
			s.Radius(10),
			s.Background(colorCodeBg),
			s.BorderColor(colorCodeBorder),
			s.BorderWidth(1),
			s.Gap(8),
		)).Children(func() {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
				ui.Icon(svgPhoto).Style(s.Of(s.Size(20, 20), s.TextColor(colorBrand)))
				ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2))).Children(func() {
					ui.Text(media.FileName).Style(s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true), s.Ellipsis("…")))
					ui.Text(formatByteSize(media.SizeBytes)).Style(s.Of(s.FontSize(11), s.TextColor(colorBubbleMuted)))
				})
				if !media.Downloading {
					ui.Button("下载图片").OnClick(func() {
						mgr.DownloadMessageMedia(msg)
					})
				}
			})
			if media.Downloading {
				ui.ProgressBar(media.Progress).Style(s.Of(s.Width(s.Fill), s.Height(5), s.TextColor(colorBrand)))
			}
			if media.Error != "" {
				ui.Text("下载失败：" + media.Error).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.Danger)))
			}
		})
		return
	}

	// File / Document / Video / Voice attachment card.
	ui.Column().Style(s.Of(
		s.Width(300),
		s.Padding(10, 12),
		s.Radius(10),
		s.Background(colorCodeBg),
		s.BorderColor(colorCodeBorder),
		s.BorderWidth(1),
		s.Gap(8),
	)).Children(func() {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(10))).Children(func() {
			ui.Box().Style(s.Of(
				s.Size(36, 36),
				s.NoShrink(true),
				s.Radius(8),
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
				if media.LocalPath != "" && !media.Downloading {
					meta += " · 已缓存"
				}
				ui.Text(meta).Style(s.Of(s.FontSize(11), s.TextColor(colorBubbleMuted)))
			})
		})

		if media.Downloading {
			ui.ProgressBar(media.Progress).Style(s.Of(s.Width(s.Fill), s.Height(5), s.TextColor(colorBrand)))
		} else if media.LocalPath != "" {
			localPath := media.LocalPath
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
				ui.Button("打开文件").OnClick(func() {
					_ = mygo.Shell.OpenPath(localPath)
				})
				ui.Button("定位文件").OnClick(func() {
					_ = mygo.Shell.RevealItem(localPath)
				})
			})
		} else {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.End))).Children(func() {
				ui.Button("下载文件").OnClick(func() {
					mgr.DownloadMessageMedia(msg)
				})
			})
		}

		if media.Error != "" {
			ui.Text("传输失败：" + media.Error).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.Danger)))
		}
	})
}

// imageLightboxDialog displays a full-size preview of a clicked photo message.
func imageLightboxDialog(mgr *app.AccountManager) {
	ui.Dialog(mgr.State.LightboxOpen, func(panel ui.Element) {
		panel.Style(s.Of(
			s.MaxWidth(860),
			s.Padding(16),
			s.Radius(14),
			s.Gap(12),
		))

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Text("图片预览").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1)))
			ui.Button("打开原图").OnClick(func() {
				if p := mgr.State.LightboxPath.Peek(); p != "" {
					_ = mygo.Shell.OpenPath(p)
				}
			})
			ui.Button("定位文件").OnClick(func() {
				if p := mgr.State.LightboxPath.Peek(); p != "" {
					_ = mygo.Shell.RevealItem(p)
				}
			})
			ui.Button("关闭").Label("关闭图片预览").OnClick(func() {
				mgr.CloseLightbox()
			})
		})

		ui.DynamicOn(mgr.State.LightboxPath.Get, func(path string) {
			if path == "" {
				return
			}
			if bmp, err := mgr.LoadBitmap(path, 1200); err == nil && bmp != nil {
				ui.Image(bmp).
					Fit(ui.Contain).
					Style(s.Of(
						s.MaxWidth(820),
						s.MaxHeight(540),
						s.Radius(10),
					))
			} else {
				ui.Text("无法解码图片：" + path).Style(s.TextColor(s.Palette.Danger))
			}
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

// pickAndAttachFile opens the OS native file chooser in a background goroutine and stages the selected file.
func pickAndAttachFile(mgr *app.AccountManager) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: "选择要发送的图片或文件",
		})
		if err != nil || len(paths) == 0 {
			return
		}
		mgr.AttachFile(paths[0])
	}()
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
