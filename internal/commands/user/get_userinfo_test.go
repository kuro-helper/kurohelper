package user

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"kurohelper/internal/cache"
	"kurohelper/internal/commands"
	"kurohelper/internal/discord"

	"kurohelperservice"
	"kurohelperservice/db"
)

func TestSelectedUserDiscordID(t *testing.T) {
	for _, tc := range []struct {
		option *discordgo.ApplicationCommandInteractionDataOption
		want   string
	}{
		{nil, ""},
		{&discordgo.ApplicationCommandInteractionDataOption{Name: "user", Value: " 123 "}, "123"},
		{&discordgo.ApplicationCommandInteractionDataOption{Name: "user", Value: " "}, ""},
		{&discordgo.ApplicationCommandInteractionDataOption{Name: "user", Value: 123}, ""},
	} {
		data := discordgo.ApplicationCommandInteractionData{}
		if tc.option != nil {
			data.Options = append(data.Options, tc.option)
		}
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			Type: discordgo.InteractionApplicationCommand, Data: data,
		}}
		if got, ok := selectedUserDiscordID(i); got != tc.want || ok != (tc.want != "") {
			t.Errorf("option %+v: got (%q, %t), want %q", tc.option, got, ok, tc.want)
		}
	}
}

func TestSummarizeUserGames(t *testing.T) {
	games := []db.UserGame{
		{GameErogsID: 1},
		{GameErogsID: 2, Status: db.UserGameStatusFinished, WishListMark: true},
		{GameErogsID: 3, Status: db.UserGameStatusPlaying},
		{GameErogsID: 4, WishListMark: true},
		{GameErogsID: 5, BlackListMark: true},
	}
	got, completed, wishes := summarizeUserGames(games)
	if !reflect.DeepEqual(got, games[1:]) {
		t.Errorf("display games = %+v, want %+v", got, games[1:])
	}
	if completed != 1 || wishes != 2 {
		t.Errorf("completed = %d, wishes = %d, want 1 and 2", completed, wishes)
	}

	got, completed, wishes = summarizeUserGames(games[:1])
	if len(got) != 0 || completed != 0 || wishes != 0 {
		t.Errorf("empty record produced games=%v, completed=%d, wishes=%d", got, completed, wishes)
	}
}

func TestBuildUserInfoComponents(t *testing.T) {
	date := time.Date(2026, 1, 2, 12, 0, 0, 0, time.Local)
	info := UserInfo{
		User:              db.User{Name: "小黑", CreatedAt: date, Titles: []db.Title{{Name: "玩家"}}},
		Avatar:            "https://example.org/avatar.png",
		BrandStatistics:   []db.BrandCount{{BrandName: "甲", Count: 2}, {BrandName: "乙", Count: 2}},
		VoiceActorRanking: "🏆1. **聲優**（2 款）",
		CompletedCount:    7,
		WishCount:         5,
	}
	games := []db.UserGame{{
		GameErogs: &db.GameErogs{Name: "測試遊戲", BrandErogs: &db.BrandErogs{Name: "甲"}, Image: "https://example.org/cover.jpg"},
		Status:    db.UserGameStatusFinished, WishListMark: true, FinishedDate: &date,
	}}
	row := &discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{Label: "◀️", CustomID: "previous", Style: discordgo.PrimaryButton},
	}}
	first := buildUserInfoPage(info, games, 1)
	if len(first.games) != 1 || first.games[0].text != "**1. 測試遊戲 | 甲**\n✅ ❤️\n完成日期：2026-01-02" {
		t.Errorf("first game = %+v", first.games)
	}
	page := buildUserInfoPage(info, games, 11)
	components := buildUserInfoComponents(page, row)
	container := components[0].(discordgo.Container)
	header := container.Components[0].(discordgo.Section)
	if got := header.Components[0].(discordgo.TextDisplay).Content; got != "## 小黑 的個人資料\n資料建檔日期：2026-01-02" {
		t.Errorf("unexpected header %q", got)
	}
	if got := header.Accessory.(*discordgo.Thumbnail).Media.URL; got != info.Avatar {
		t.Errorf("unexpected avatar %q", got)
	}
	var fields []string
	for _, component := range container.Components {
		if display, ok := component.(discordgo.TextDisplay); ok {
			fields = append(fields, display.Content)
		}
	}
	want := []string{
		"### 稱號\n**玩家**",
		"### 玩過最多（公司品牌）\n⭐⭐⭐⭐⭐ **甲 | 乙: (2)**",
		"### 接觸最多聲優\n" + info.VoiceActorRanking,
		"### 遊戲列表（✅ 已玩 7 / ❤️ 收藏 5）",
		commands.GameFlagsLegend,
	}
	if !reflect.DeepEqual(fields, want) {
		t.Errorf("fields = %q, want %q", fields, want)
	}
	section := container.Components[len(container.Components)-2].(discordgo.Section)
	if got := section.Components[0].(discordgo.TextDisplay).Content; got != "**11. 測試遊戲 | 甲**\n✅ ❤️\n完成日期：2026-01-02" {
		t.Errorf("unexpected game row %q", got)
	}
	if got := section.Accessory.(*discordgo.Thumbnail).Media.URL; got != games[0].GameErogs.Image {
		t.Errorf("unexpected cover %q", got)
	}
	if container.Components[len(container.Components)-1] != row {
		t.Error("missing navigation row")
	}
}

func TestEmptyUserInfoPage(t *testing.T) {
	page := buildUserInfoPage(UserInfo{VoiceActorRanking: loadVoiceActorRanking(nil)}, nil, 1)
	if page.titles != "**無稱號**" || page.brands != "**無資料**" || len(page.games) != 0 || page.voiceActors != "**無資料**" {
		t.Errorf("unexpected empty page: %+v", page)
	}
	components := buildUserInfoComponents(page, nil)
	content := components[0].(discordgo.Container).Components
	if got := content[len(content)-1].(discordgo.TextDisplay).Content; got != "**無資料**" {
		t.Errorf("unexpected empty list %q", got)
	}
	for _, component := range content {
		if component == nil || component.Type() == discordgo.ActionsRowComponent {
			t.Error("empty page must not include a navigation row")
		}
	}
}

func TestUserInfoMissingGame(t *testing.T) {
	game := db.UserGame{WishListMark: true}
	if got := formatUserGameLine(11, &game); got != "**11. 未知遊戲**\n❤️\n完成日期：無" {
		t.Errorf("missing game: got %q", got)
	}
}

func TestUserGameZeroFinishedDate(t *testing.T) {
	game := db.UserGame{GameErogs: &db.GameErogs{Name: "測試遊戲"}, Status: db.UserGameStatusFinished, FinishedDate: &time.Time{}}
	if got := formatUserGameLine(158, &game); got != "**158. 測試遊戲**\n✅\n完成日期：無" {
		t.Errorf("zero finished date: got %q", got)
	}
}

func TestUserGameCoverURL(t *testing.T) {
	const primary = "https://example.org/cover.jpg"
	const fallback = "https://example.org/fallback.jpg"
	for _, tc := range []struct {
		game *db.GameErogs
		want string
	}{
		{&db.GameErogs{Image: primary, GameImageURL: fallback}, primary},
		{&db.GameErogs{Image: "invalid", GameImageURL: " " + fallback}, fallback},
		{&db.GameErogs{}, commands.PlaceholderImageURL},
		{nil, commands.PlaceholderImageURL},
	} {
		if got := userGameCoverURL(tc.game); got != tc.want {
			t.Errorf("cover for %+v = %q, want %q", tc.game, got, tc.want)
		}
	}
}

func TestPaginateUserInfo(t *testing.T) {
	games := make([]db.UserGame, 11)
	for i := range games {
		games[i].GameErogs = &db.GameErogs{Name: fmt.Sprintf("遊戲%d", i+1)}
	}
	for _, tc := range []struct {
		total, page int
		first, last int
		label       string
		// 首頁、上一頁、下一頁、末頁。0 代表按鈕停用。
		targets [4]int
	}{
		{0, 1, 0, 0, "", [4]int{}},
		{5, 1, 1, 5, "", [4]int{}},
		{6, 1, 1, 5, "1/2", [4]int{0, 0, 2, 0}},
		{6, 2, 6, 6, "2/2", [4]int{0, 1, 0, 0}},
		{10, 2, 6, 10, "2/2", [4]int{0, 1, 0, 0}},
		{11, 1, 1, 5, "1/3", [4]int{0, 0, 2, 3}},
		{11, 2, 6, 10, "2/3", [4]int{0, 1, 3, 0}},
		{11, 3, 11, 11, "3/3", [4]int{1, 2, 0, 0}},
		{11, -1, 1, 5, "1/3", [4]int{0, 0, 2, 3}},
		{11, 0, 1, 5, "1/3", [4]int{0, 0, 2, 3}},
		{11, 4, 11, 11, "3/3", [4]int{1, 2, 0, 0}},
	} {
		t.Run(fmt.Sprintf("%d_games_page_%d", tc.total, tc.page), func(t *testing.T) {
			info := UserInfo{UserGames: games[:tc.total]}
			page, row, err := paginateUserInfo(info, tc.page, "profile")
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			for n := tc.first; n > 0 && n <= tc.last; n++ {
				want = append(want, fmt.Sprintf("**%d. 遊戲%d**\n完成日期：無", n, n))
			}
			var got []string
			content := buildUserInfoComponents(page, row)[0].(discordgo.Container).Components
			for _, component := range content[1:] {
				if section, ok := component.(discordgo.Section); ok {
					got = append(got, section.Components[0].(discordgo.TextDisplay).Content)
					if section.Accessory.(*discordgo.Thumbnail).Media.URL != commands.PlaceholderImageURL {
						t.Error("expected fallback thumbnail")
					}
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("games = %q, want %q", got, want)
			}
			if tc.label == "" {
				if row != nil {
					t.Error("single page should have no navigation")
				}
				return
			}
			if row == nil || len(row.Components) != 5 {
				t.Fatalf("unexpected navigation row: %+v", row)
			}
			if label := row.Components[2].(discordgo.Button); !label.Disabled || label.Label != tc.label {
				t.Errorf("page indicator = %+v, want %s", label, tc.label)
			}
			for i, index := range []int{0, 1, 3, 4} {
				button := row.Components[index].(discordgo.Button)
				target := tc.targets[i]
				if button.Disabled != (target == 0) {
					t.Errorf("button %s disabled = %t, want target %d", button.Label, button.Disabled, target)
				}
				if target == 0 {
					continue
				}
				cid, err := discord.ParseCIDV2(button.CustomID)
				if err != nil {
					t.Fatal(err)
				}
				p, err := cid.ToPageCIDV2()
				if err != nil || p.CommandName != userInfoCommandName || p.BehaviorID != discord.PageBehavior ||
					p.CacheID != "profile" || p.Value != target {
					t.Errorf("button %s: got %+v, %v, want page %d", button.Label, p, err, target)
				}
			}
		})
	}
}

func TestUserInfoComponentResponses(t *testing.T) {
	info := UserInfo{Avatar: "https://example.org/avatar.png", UserGames: make([]db.UserGame, 11)}
	for i := range info.UserGames {
		info.UserGames[i].GameErogs = &db.GameErogs{Name: fmt.Sprintf("遊戲%d", i+1)}
	}
	cache.UserInfoCache.Set("profile", info)
	for _, tc := range []struct {
		cid, want string
	}{
		{"個人資料::profile:P:2", "**6. 遊戲6**"},
		{"個人資料::profile:P:3", "**11. 遊戲11**"},
		{"個人資料::expired:P:2", "快取過期，請重新查詢"},
		{"個人資料::profile:P:abc", "無效的操作，請重新查詢"},
		{"個人資料::profile:S:1", "無效的操作，請重新查詢"},
	} {
		t.Run(tc.cid, func(t *testing.T) {
			cid, err := discord.ParseCIDV2(tc.cid)
			if err != nil {
				t.Fatal(err)
			}
			session, err := discordgo.New("")
			if err != nil {
				t.Fatal(err)
			}
			transport := &userInfoTransport{}
			session.Client.Transport = transport
			interaction := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
				ID: "1", AppID: "2", Type: discordgo.InteractionMessageComponent,
			}}
			(&GetUserinfo{}).HandleComponent(session, interaction, cid)
			if len(transport.requests) != 2 {
				t.Fatalf("got %d requests, want defer and edit", len(transport.requests))
			}
			ack, edit := transport.requests[0], transport.requests[1]
			if ack.method != http.MethodPost || ack.Type != discordgo.InteractionResponseDeferredMessageUpdate {
				t.Errorf("unexpected acknowledgement: %+v", ack)
			}
			if edit.method != http.MethodPatch || !strings.HasSuffix(edit.path, "/messages/@original") ||
				edit.Flags != discordgo.MessageFlagsIsComponentsV2 || edit.Embeds != nil {
				t.Errorf("unexpected message edit: %+v", edit)
			}
			if !strings.Contains(string(edit.Components), tc.want) {
				t.Errorf("missing %q in %s", tc.want, edit.Components)
			}
		})
	}
}

// 攔截 discordgo 序列化後的請求，測試不連線到 Discord。
type userInfoTransport struct {
	requests []userInfoRequest
}

type userInfoRequest struct {
	method, path       string
	Type               discordgo.InteractionResponseType
	Flags              discordgo.MessageFlags
	Embeds, Components json.RawMessage
}

func (tr *userInfoTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	req := userInfoRequest{method: r.Method, path: r.URL.Path}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return nil, err
	}
	tr.requests = append(tr.requests, req)
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
}

func TestCachedUserInfo(t *testing.T) {
	want := UserInfo{
		User:              db.User{Titles: []db.Title{{Name: "玩家"}}},
		UserGames:         []db.UserGame{{GameErogsID: 42, Status: db.UserGameStatusFinished}},
		CompletedCount:    1,
		BrandStatistics:   []db.BrandCount{{BrandName: "品牌", Count: 1}},
		VoiceActorRanking: "聲優排名",
	}
	cache.UserInfoCache.Set(t.Name(), want)
	got, err := cachedUserInfo(t.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cached profile = %+v, want %+v", got, want)
	}

	cache.UserInfoCache.Set(t.Name()+"/other", "other command")
	for _, key := range []string{t.Name() + "/missing", t.Name() + "/other"} {
		if _, err := cachedUserInfo(key); !errors.Is(err, kurohelperservice.ErrCacheLost) {
			t.Errorf("%s: got %v, want ErrCacheLost", key, err)
		}
	}
}
