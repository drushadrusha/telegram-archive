package main

import (
	"path/filepath"

	"github.com/gotd/td/tg"
)

func defaultArchiveWallPapers() []tg.WallPaperClass {
	wp := func(id int64, dark bool, bg1, bg2, bg3, bg4, rot int) *tg.WallPaperNoFile {
		return &tg.WallPaperNoFile{
			ID:      id,
			Default: id == 1,
			Dark:    dark,
			Settings: tg.WallPaperSettings{
				BackgroundColor:       bg1,
				SecondBackgroundColor: bg2,
				ThirdBackgroundColor:  bg3,
				FourthBackgroundColor: bg4,
				Rotation:              rot,
			},
		}
	}
	return []tg.WallPaperClass{
		wp(1, false, 0xdbddbb, 0x6ba587, 0xd5d88d, 0x88b884, 0),
		wp(2, false, 0xdcebf7, 0x9ec5e5, 0xc3ddf0, 0x8ab8dc, 45),
		wp(3, false, 0xf8dce6, 0xe8b4c8, 0xf2cad8, 0xdca0b8, 90),
		wp(4, false, 0xfde2c8, 0xf6b88e, 0xfad1a8, 0xeca07a, 135),
		wp(5, false, 0xe6e1f9, 0xbcb0ec, 0xd2c8f4, 0x9f92e0, 180),
		wp(6, false, 0xd2f4ea, 0x89d8c2, 0xb4e8d8, 0x66c2a8, 225),
		wp(7, true, 0x182533, 0x243447, 0x1e2c3a, 0x141d26, 0),
		wp(8, true, 0x0f0f0f, 0x1c1c28, 0x151520, 0x0b0b12, 45),
		wp(9, true, 0x17212b, 0x1f3042, 0x1b2836, 0x131c24, 90),
		wp(10, true, 0x23141c, 0x381e2c, 0x2d1824, 0x1a0e14, 135),
		wp(11, true, 0x102520, 0x1c3d35, 0x15312a, 0x0c1b17, 180),
		wp(12, true, 0x1c192b, 0x2c2647, 0x241f3a, 0x141220, 225),
	}
}

var langPackCache = newDiskCache(filepath.Join("data", "langpack"))

func liveLangPackClient() *tg.Client {
	live.Lock()
	defer live.Unlock()
	if live.state == "ready" && live.client != nil {
		return live.client.API()
	}
	return nil
}

func loadLangCacheFile(name string) ([]byte, bool) {
	return langPackCache.get(name)
}

func saveLangCacheFile(name string, data []byte) {
	langPackCache.set(name, data)
}

func defaultArchiveThemes() []tg.Theme {
	grad := func(bg1, bg2, bg3, bg4 int) *tg.WallPaperNoFile {
		return &tg.WallPaperNoFile{
			Default: true,
			Settings: tg.WallPaperSettings{
				BackgroundColor:       bg1,
				SecondBackgroundColor: bg2,
				ThirdBackgroundColor:  bg3,
				FourthBackgroundColor: bg4,
			},
		}
	}
	return []tg.Theme{
		{
			ID: 1, Default: true, ForChat: true, Slug: "classic", Title: "Classic", Emoticon: "🏠",
			Settings: []tg.ThemeSettings{
				{
					BaseTheme:     &tg.BaseThemeClassic{},
					AccentColor:   0x168acd,
					MessageColors: []int{0xefffde},
					Wallpaper:     grad(0xdbddbb, 0x6ba587, 0xd5d88d, 0x88b884),
				},
				{
					BaseTheme:     &tg.BaseThemeNight{},
					AccentColor:   0x5288c1,
					MessageColors: []int{0x2b5278},
					Wallpaper:     grad(0x182533, 0x243447, 0x1e2c3a, 0x141d26),
				},
			},
		},
		{
			ID: 2, Default: true, ForChat: true, Slug: "day", Title: "Day", Emoticon: "☀️",
			Settings: []tg.ThemeSettings{
				{
					BaseTheme:     &tg.BaseThemeClassic{},
					AccentColor:   0x3390ec,
					MessageColors: []int{0xeeffde},
					Wallpaper:     grad(0xdcebf7, 0x9ec5e5, 0xc3ddf0, 0x8ab8dc),
				},
				{
					BaseTheme:     &tg.BaseThemeDay{},
					AccentColor:   0x3390ec,
					MessageColors: []int{0xeeffde},
					Wallpaper:     grad(0xdcebf7, 0x9ec5e5, 0xc3ddf0, 0x8ab8dc),
				},
			},
		},
		{
			ID: 3, Default: true, ForChat: true, Slug: "night", Title: "Night", Emoticon: "🌙",
			Settings: []tg.ThemeSettings{
				{
					BaseTheme:     &tg.BaseThemeClassic{},
					AccentColor:   0x6c5ce7,
					MessageColors: []int{0xe8e4fc},
					Wallpaper:     grad(0x2c2e43, 0x4b4e6d, 0x3b3d58, 0x222436),
				},
				{
					BaseTheme:     &tg.BaseThemeNight{},
					AccentColor:   0x8774e1,
					MessageColors: []int{0x766ac8},
					Wallpaper:     grad(0x0f0f0f, 0x1c1c28, 0x151520, 0x0b0b12),
				},
			},
		},
		{
			ID: 4, Default: true, ForChat: true, Slug: "tinted", Title: "Tinted", Emoticon: "💎",
			Settings: []tg.ThemeSettings{
				{
					BaseTheme:     &tg.BaseThemeClassic{},
					AccentColor:   0x3e88c7,
					MessageColors: []int{0xdceefb},
					Wallpaper:     grad(0x2a4563, 0x486d94, 0x38597c, 0x1f354d),
				},
				{
					BaseTheme:     &tg.BaseThemeTinted{},
					AccentColor:   0x6ab3f3,
					MessageColors: []int{0x2b5278},
					Wallpaper:     grad(0x17212b, 0x1f3042, 0x1b2836, 0x131c24),
				},
			},
		},
		{
			ID: 5, Default: true, ForChat: true, Slug: "arctic", Title: "Arctic", Emoticon: "❄️",
			Settings: []tg.ThemeSettings{
				{
					BaseTheme:     &tg.BaseThemeClassic{},
					AccentColor:   0x2196f3,
					MessageColors: []int{0xe3f2fd},
					Wallpaper:     grad(0xe8f4f8, 0xbfe0ec, 0xd4eaf2, 0xa8d5e5),
				},
				{
					BaseTheme:     &tg.BaseThemeDay{},
					AccentColor:   0x2196f3,
					MessageColors: []int{0xe3f2fd},
					Wallpaper:     grad(0xe8f4f8, 0xbfe0ec, 0xd4eaf2, 0xa8d5e5),
				},
				{
					BaseTheme:     &tg.BaseThemeNight{},
					AccentColor:   0x64b5f6,
					MessageColors: []int{0x1e3a52},
					Wallpaper:     grad(0x10202e, 0x1c3448, 0x162a3b, 0x0c1824),
				},
			},
		},
		{
			ID: 6, Default: true, ForChat: true, Slug: "rose", Title: "Rose", Emoticon: "🌸",
			Settings: []tg.ThemeSettings{
				{
					BaseTheme:     &tg.BaseThemeClassic{},
					AccentColor:   0xd84b84,
					MessageColors: []int{0xfce4ec},
					Wallpaper:     grad(0xf8dce6, 0xe8b4c8, 0xf2cad8, 0xdca0b8),
				},
				{
					BaseTheme:     &tg.BaseThemeDay{},
					AccentColor:   0xd84b84,
					MessageColors: []int{0xfce4ec},
					Wallpaper:     grad(0xf8dce6, 0xe8b4c8, 0xf2cad8, 0xdca0b8),
				},
				{
					BaseTheme:     &tg.BaseThemeNight{},
					AccentColor:   0xf06292,
					MessageColors: []int{0x5c2b3f},
					Wallpaper:     grad(0x23141c, 0x381e2c, 0x2d1824, 0x1a0e14),
				},
			},
		},
	}
}

