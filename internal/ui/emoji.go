package tgview

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type emojiEntry struct {
	Char     string
	Name     string
	Keywords string
}

type emojiCategory struct {
	ID    string
	Icon  string
	Label string
	Items []emojiEntry
}

var defaultRecentEmojis = []emojiEntry{
	{Char: "😀", Name: "开心大笑", Keywords: "笑 开心 smile grin happy"},
	{Char: "😂", Name: "笑哭", Keywords: "笑哭 哈哈 joy lol laugh"},
	{Char: "🥰", Name: "满心欢喜", Keywords: "喜欢 爱 开心 love hearts"},
	{Char: "😍", Name: "花痴", Keywords: "爱 心动 heart eyes"},
	{Char: "🤔", Name: "思考", Keywords: "思考 疑问 think hmm"},
	{Char: "👍", Name: "点赞", Keywords: "赞 好 棒 thumbs up ok"},
	{Char: "🔥", Name: "火热", Keywords: "火 燃 热门 fire hot"},
	{Char: "🚀", Name: "火箭起飞", Keywords: "火箭 发布 起飞 rocket launch"},
	{Char: "❤️", Name: "红心", Keywords: "心 爱 喜欢 heart red love"},
	{Char: "🎉", Name: "庆祝礼花", Keywords: "庆祝 派对 恭喜 party tada"},
	{Char: "👀", Name: "围观", Keywords: "看 眼睛 围观 eyes look"},
	{Char: "🙏", Name: "感谢拜托", Keywords: "感谢 谢谢 拜托 thanks pray"},
	{Char: "😎", Name: "酷", Keywords: "酷 墨镜 cool sunglasses"},
	{Char: "😭", Name: "大哭", Keywords: "哭 难过 cry sob sad"},
	{Char: "✨", Name: "闪耀", Keywords: "闪 星星 亮点 sparkles star"},
	{Char: "👌", Name: "OK", Keywords: "ok 好的 没问题"},
}

var emojiCategories = []emojiCategory{
	{
		ID:    "smileys",
		Icon:  "😀",
		Label: "表情",
		Items: []emojiEntry{
			{Char: "😀", Name: "开心大笑", Keywords: "笑 开心 smile grin"},
			{Char: "😃", Name: "露齿笑", Keywords: "笑 开心 smiley"},
			{Char: "😄", Name: "眉开眼笑", Keywords: "笑 开心 happy"},
			{Char: "😁", Name: "嘻嘻", Keywords: "笑 嘻嘻 grin"},
			{Char: "😆", Name: "哈哈大笑", Keywords: "笑 哈哈 laugh"},
			{Char: "😅", Name: "尴尬苦笑", Keywords: "汗 尴尬 sweat smile"},
			{Char: "🤣", Name: "笑得打滚", Keywords: "笑 哈哈 rofl"},
			{Char: "😂", Name: "笑哭", Keywords: "笑哭 哈哈 joy lol"},
			{Char: "🙂", Name: "微笑", Keywords: "微笑 slight smile"},
			{Char: "😉", Name: "眨眼", Keywords: "眨眼 wink"},
			{Char: "😊", Name: "害羞微笑", Keywords: "微笑 害羞 blush"},
			{Char: "😇", Name: "天使微笑", Keywords: "天使 善良 angel"},
			{Char: "🥰", Name: "满心欢喜", Keywords: "喜欢 爱 love"},
			{Char: "😍", Name: "花痴", Keywords: "爱 心动 heart eyes"},
			{Char: "🤩", Name: "星星眼", Keywords: "崇拜 星星 star"},
			{Char: "😘", Name: "飞吻", Keywords: "吻 爱 kiss"},
			{Char: "😋", Name: "馋嘴", Keywords: "好吃 美味 yum"},
			{Char: "😛", Name: "吐舌", Keywords: "调皮 吐舌 tongue"},
			{Char: "😜", Name: "挤眼吐舌", Keywords: "调皮 眨眼 wink tongue"},
			{Char: "🤪", Name: "滑稽", Keywords: "滑稽 搞怪 zany"},
			{Char: "🤗", Name: "抱抱", Keywords: "拥抱 抱抱 hug"},
			{Char: "🤭", Name: "捂嘴偷笑", Keywords: "偷笑 捂嘴 giggle"},
			{Char: "🤫", Name: "嘘", Keywords: "安静 嘘 shush"},
			{Char: "🤔", Name: "思考", Keywords: "思考 疑问 think"},
			{Char: "🤐", Name: "闭嘴", Keywords: "闭嘴 保密 zipper"},
			{Char: "🤨", Name: "挑眉", Keywords: "怀疑 挑眉 eyebrow"},
			{Char: "😐", Name: "面无表情", Keywords: "无语 平静 neutral"},
			{Char: "😏", Name: "得意坏笑", Keywords: "得意 坏笑 smirk"},
			{Char: "😒", Name: "无语", Keywords: "无语 不爽 unamused"},
			{Char: "🙄", Name: "翻白眼", Keywords: "白眼 无语 roll eyes"},
			{Char: "😬", Name: "呲牙尴尬", Keywords: "尴尬 grimace"},
			{Char: "😌", Name: "松口气", Keywords: "安心 放松 relieved"},
			{Char: "😔", Name: "失落", Keywords: "失落 难过 pensive"},
			{Char: "😪", Name: "犯困", Keywords: "困 睡觉 sleepy"},
			{Char: "😴", Name: "睡着了", Keywords: "睡觉 晚安 sleeping"},
			{Char: "😷", Name: "戴口罩", Keywords: "口罩 生病 mask"},
			{Char: "🤯", Name: "震惊炸裂", Keywords: "震惊 爆炸 mind blown"},
			{Char: "😎", Name: "酷", Keywords: "酷 墨镜 cool"},
			{Char: "🥳", Name: "派对庆祝", Keywords: "派对 庆祝 party"},
			{Char: "😕", Name: "困惑", Keywords: "困惑 confused"},
			{Char: "😮", Name: "惊讶", Keywords: "惊讶 wow"},
			{Char: "😳", Name: "脸红惊讶", Keywords: "脸红 震惊 flushed"},
			{Char: "🥺", Name: "委屈恳求", Keywords: "委屈 可怜 pleading"},
			{Char: "😢", Name: "流泪", Keywords: "哭 难过 cry"},
			{Char: "😭", Name: "大哭", Keywords: "哭 大哭 sob"},
			{Char: "😱", Name: "惊恐", Keywords: "吓死 惊恐 scream"},
			{Char: "😤", Name: "生气哼", Keywords: "生气 哼 triumph"},
			{Char: "😡", Name: "暴怒", Keywords: "生气 愤怒 angry"},
		},
	},
	{
		ID:    "gestures",
		Icon:  "👋",
		Label: "手势",
		Items: []emojiEntry{
			{Char: "👋", Name: "挥手你好", Keywords: "你好 再见 挥手 wave hello bye"},
			{Char: "🤚", Name: "举手", Keywords: "举手 hand"},
			{Char: "🖐️", Name: "张开手掌", Keywords: "五 手掌 hand"},
			{Char: "👌", Name: "OK", Keywords: "ok 好的 没问题"},
			{Char: "🤌", Name: "捏指", Keywords: "完美 捏指 pinched"},
			{Char: "✌️", Name: "剪刀手胜利", Keywords: "耶 胜利 peace victory"},
			{Char: "🤞", Name: "祈祷好运", Keywords: "好运 祈祷 luck"},
			{Char: "🤟", Name: "爱你手势", Keywords: "爱你 摇滚 love"},
			{Char: "🤙", Name: "打电话给我", Keywords: "联系 666 call"},
			{Char: "👈", Name: "向左指", Keywords: "左 指 left"},
			{Char: "👉", Name: "向右指", Keywords: "右 指 right"},
			{Char: "👆", Name: "向上指", Keywords: "上 指 up"},
			{Char: "👇", Name: "向下指", Keywords: "下 指 down"},
			{Char: "👍", Name: "点赞", Keywords: "赞 好 棒 thumbs up"},
			{Char: "👎", Name: "踩", Keywords: "踩 不好 thumbs down"},
			{Char: "✊", Name: "握拳加油", Keywords: "加油 拳头 fist"},
			{Char: "👊", Name: "碰拳", Keywords: "碰拳 punch"},
			{Char: "👏", Name: "鼓掌", Keywords: "鼓掌 厉害 clap"},
			{Char: "🙌", Name: "欢呼举双手", Keywords: "欢呼 万岁 hooray"},
			{Char: "🤝", Name: "握手合作", Keywords: "握手 合作 handshake"},
			{Char: "🙏", Name: "感谢拜托", Keywords: "谢谢 感谢 拜托 pray thanks"},
			{Char: "💪", Name: "强壮加油", Keywords: "加油 肌肉 strong"},
			{Char: "👀", Name: "围观", Keywords: "看 眼睛 eyes"},
			{Char: "🧠", Name: "大脑思考", Keywords: "大脑 聪明 brain"},
		},
	},
	{
		ID:    "symbols",
		Icon:  "❤️",
		Label: "符号",
		Items: []emojiEntry{
			{Char: "❤️", Name: "红心", Keywords: "心 爱 heart love"},
			{Char: "🧡", Name: "橙心", Keywords: "橙心 heart"},
			{Char: "💛", Name: "黄心", Keywords: "黄心 heart"},
			{Char: "💚", Name: "绿心", Keywords: "绿心 heart"},
			{Char: "💙", Name: "蓝心", Keywords: "蓝心 heart"},
			{Char: "💜", Name: "紫心", Keywords: "紫心 heart"},
			{Char: "🤍", Name: "白心", Keywords: "白心 heart"},
			{Char: "💔", Name: "心碎", Keywords: "心碎 难过 broken heart"},
			{Char: "💯", Name: "满分", Keywords: "满分 100 完美 hundred"},
			{Char: "✨", Name: "闪耀", Keywords: "闪 星星 sparkles"},
			{Char: "⭐", Name: "星星", Keywords: "星星 收藏 star"},
			{Char: "🌟", Name: "亮星", Keywords: "亮星 star"},
			{Char: "⚡", Name: "闪电", Keywords: "闪电 快 zap lightning"},
			{Char: "🔥", Name: "火热", Keywords: "火 燃 fire hot"},
			{Char: "💥", Name: "爆炸", Keywords: "爆炸 震撼 boom"},
			{Char: "✅", Name: "已完成", Keywords: "完成 对勾 check done"},
			{Char: "❌", Name: "错误取消", Keywords: "错 叉 取消 cross"},
			{Char: "⚠️", Name: "警告注意", Keywords: "警告 注意 warning"},
			{Char: "💡", Name: "灵感想法", Keywords: "想法 灯泡 idea"},
			{Char: "📌", Name: "置顶图钉", Keywords: "置顶 图钉 pin"},
			{Char: "🚀", Name: "火箭起飞", Keywords: "火箭 发布 rocket"},
			{Char: "💻", Name: "写代码电脑", Keywords: "电脑 代码 laptop code"},
			{Char: "🐛", Name: "Bug", Keywords: "bug 虫子 debug"},
			{Char: "🔧", Name: "修复工具", Keywords: "修复 工具 wrench fix"},
		},
	},
	{
		ID:    "life",
		Icon:  "🎉",
		Label: "生活",
		Items: []emojiEntry{
			{Char: "🎉", Name: "礼花庆祝", Keywords: "庆祝 礼花 恭喜 party tada"},
			{Char: "🎊", Name: "彩带球", Keywords: "庆祝 彩带 confetti"},
			{Char: "🎈", Name: "气球", Keywords: "气球 生日 balloon"},
			{Char: "🎁", Name: "礼物", Keywords: "礼物 gift"},
			{Char: "🏆", Name: "奖杯第一", Keywords: "奖杯 冠军 trophy"},
			{Char: "☕", Name: "咖啡", Keywords: "咖啡 提神 coffee"},
			{Char: "🍵", Name: "热茶", Keywords: "茶 tea"},
			{Char: "🍺", Name: "啤酒干杯", Keywords: "啤酒 干杯 beer"},
			{Char: "🍕", Name: "披萨", Keywords: "披萨 吃的 pizza"},
			{Char: "🍔", Name: "汉堡", Keywords: "汉堡 burger"},
			{Char: "🍜", Name: "拉面", Keywords: "面条 拉面 ramen"},
			{Char: "🍰", Name: "蛋糕", Keywords: "蛋糕 甜点 cake"},
			{Char: "🐱", Name: "小猫", Keywords: "猫 可爱 cat"},
			{Char: "🐶", Name: "小狗", Keywords: "狗 可爱 dog"},
			{Char: "🐼", Name: "熊猫", Keywords: "熊猫 panda"},
			{Char: "🦊", Name: "狐狸", Keywords: "狐狸 fox"},
			{Char: "🌸", Name: "樱花", Keywords: "樱花 花 blossom"},
			{Char: "🌹", Name: "玫瑰花", Keywords: "玫瑰 花 rose"},
			{Char: "☀️", Name: "晴天太阳", Keywords: "太阳 晴天 sun"},
			{Char: "🌙", Name: "月亮晚安", Keywords: "月亮 晚安 moon"},
			{Char: "🌈", Name: "彩虹", Keywords: "彩虹 rainbow"},
			{Char: "🎵", Name: "音乐", Keywords: "音乐 歌 music"},
			{Char: "📷", Name: "相机拍照", Keywords: "相机 照片 camera"},
			{Char: "✈️", Name: "飞机旅行", Keywords: "飞机 旅行 airplane"},
		},
	},
}

// emojiPickerPopover mounts an upward Telegram-style Emoji picker anchored to the smiley button inside the composer.
func emojiPickerPopover(anchor ui.Element, open *ui.Signal[bool], onPick func(emoji string)) {
	activeTab := ui.NewSignal("recent")
	query := ui.NewSignal("")
	recent := ui.NewSignalFunc(slices.Clone(defaultRecentEmojis), slices.Equal)

	recordRecent := func(item emojiEntry) {
		recent.Update(func(cur []emojiEntry) []emojiEntry {
			out := make([]emojiEntry, 0, len(cur)+1)
			out = append(out, item)
			for _, existing := range cur {
				if existing.Char != item.Char {
					out = append(out, existing)
				}
				if len(out) >= 24 {
					break
				}
			}
			return out
		})
	}

	visibleItems := ui.NewMemoFunc(func() []emojiEntry {
		q := strings.ToLower(strings.TrimSpace(query.Get()))
		if q != "" {
			seen := make(map[string]struct{})
			out := make([]emojiEntry, 0, 24)
			for _, cat := range emojiCategories {
				for _, item := range cat.Items {
					if _, dup := seen[item.Char]; dup {
						continue
					}
					if strings.Contains(strings.ToLower(item.Name), q) ||
						strings.Contains(strings.ToLower(item.Keywords), q) ||
						strings.Contains(item.Char, q) {
						seen[item.Char] = struct{}{}
						out = append(out, item)
					}
				}
			}
			return out
		}

		tab := activeTab.Get()
		if tab == "recent" {
			return recent.Get()
		}
		for _, cat := range emojiCategories {
			if cat.ID == tab {
				return cat.Items
			}
		}
		return recent.Get()
	}, slices.Equal)

	ui.Popover(anchor, open, func(panel ui.Element) {
		panel.
			Material(glassMatPopover).
			Style(s.Of(
				s.Width(342),
				s.Height(336),
				s.BorderColor(colorPopoverBorder),
				s.BorderWidth(1),
				s.Radius(16),
				shadowFloatingPanel,
				s.Padding(10),
				s.Gap(8),
			))

		// Search input for quick emoji lookup.
		ui.SearchField(query).
			Placeholder("搜索表情（笑、心、赞、火箭…）").
			Label("搜索表情").
			Style(s.Of(s.Width(s.Fill), s.Radius(10)))

		// Category tab strip (hidden while filtering by search query).
		ui.Show(func() bool {
			return strings.TrimSpace(query.Get()) == ""
		}, func() {
			ui.Row().Style(s.Of(
				s.Width(s.Fill),
				s.Gap(4),
				s.Align(s.Center),
			)).Children(func() {
				renderTab := func(id, icon, label string) {
					ui.ButtonBase().
						Label("表情分类 " + label).
						Tooltip(label).
						Style(s.Of(
							s.Grow(1),
							s.Height(30),
							s.Radius(9),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Gap(4),
							s.Dynamic(func() s.Attr {
								if activeTab.Get() == id {
									return s.Of(
										s.Background(colorPopoverSelected),
										s.TextColor(colorBrand),
									)
								}
								return s.Of(
									s.TextColor(s.Palette.TextMuted),
									s.Hover(s.Background(colorPopoverRowHover)),
								)
							}),
						)).
						OnClick(func() {
							activeTab.Set(id)
						}).
						Children(func() {
							ui.Text(icon).Style(s.FontSize(14))
							ui.Text(label).Style(s.Of(s.FontSize(11), s.FontWeight(s.Semibold)))
						})
				}

				renderTab("recent", "🕒", "常用")
				for _, cat := range emojiCategories {
					renderTab(cat.ID, cat.Icon, cat.Label)
				}
			})
		})

		// Scrollable emoji grid.
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Grow(1),
			s.MinHeight(0),
			s.Overflow(s.Scroll),
		)).Children(func() {
			ui.Dynamic(func() {
				items := visibleItems.Get()
				if len(items) == 0 {
					ui.Column().Style(s.Of(
						s.Width(s.Fill),
						s.Padding(24),
						s.Align(s.Center),
					)).Children(func() {
						ui.Text("未找到匹配的表情").Style(s.Of(
							s.FontSize(12),
							s.TextColor(s.Palette.TextMuted),
						))
					})
					return
				}

				ui.Row().Style(s.Of(
					s.Width(s.Fill),
					s.Wrap(true),
					s.Gap(4),
				)).Children(func() {
					for _, item := range items {
						entry := item
						ui.ButtonBase().
							Label("表情 " + entry.Char).
							Tooltip(entry.Name).
							Style(s.Of(
								s.Size(36, 36),
								s.Radius(8),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.Hover(s.Background(colorPopoverRowHover)),
							)).
							OnClick(func() {
								recordRecent(entry)
								onPick(entry.Char)
							}).
							Children(func() {
								ui.Text(entry.Char).Style(s.FontSize(20))
							})
					}
				})
			})
		})
	}, ui.Placement{
		Side:   ui.SideTop,
		Align:  s.End,
		Offset: 10,
	})
}
