package bot

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"

	"kurohelper/internal/cache"
	"kurohelper/internal/commands"
	"kurohelper/internal/commands/user"
	"kurohelper/internal/discord"
	"kurohelperservice/db"
	"kurohelperservice/provider/erogs"
	"kurohelperservice/provider/vndb"
)

func TestCommandDefinitions(t *testing.T) {
	for name, cmd := range commandMap {
		t.Run(name, func(t *testing.T) {
			definition := cmd.Definition()
			if definition.Name != name || definition.Description == "" {
				t.Fatalf("unexpected command definition: %+v", definition)
			}
			if _, err := json.Marshal(definition); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// 走各指令的實際翻頁處理，從快取取資料，攔截 Discord 請求檢查輸出的元件。
func TestCommandPagination(t *testing.T) {
	routes := []struct{ command, route string }{
		{"個人資料", ""}, {"公告", "list"},
		{"查詢遊戲", "erogs"}, {"查詢遊戲", "vndb"},
		{"查詢公司品牌", "erogs"}, {"查詢公司品牌", "vndb"},
		{"查詢創作者", "list"}, {"查詢創作者", "detail"},
		{"查詢歌手", "list"}, {"查詢歌手", "detail"},
		{"查詢角色", "vndb"}, {"查詢音樂", "default"},
	}
	for _, total := range []int{99, 101} {
		key := fmt.Sprintf("pagination-%d", total)
		seedPageCache(key, total*5)
		for _, tc := range routes {
			t.Run(tc.command+"/"+tc.route+"/"+key, func(t *testing.T) {
				session, err := discordgo.New("")
				if err != nil {
					t.Fatal(err)
				}
				transport := &pageTransport{}
				session.Client.Transport = transport
				id := discord.MakePageCIDV2(tc.command, tc.route, total-1, key, false)
				cid, err := discord.ParseCIDV2(id)
				if err != nil {
					t.Fatal(err)
				}
				i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
					ID: "1", AppID: "2", User: &discordgo.User{ID: "test-user"},
					Message: &discordgo.Message{ID: "3", ChannelID: "4"}, Type: discordgo.InteractionMessageComponent,
					Data: discordgo.MessageComponentInteractionData{CustomID: id},
				}}
				cmd, ok := GetSlashCommand(cid.GetCommandName()).(ComponentV2Handler)
				if !ok {
					t.Fatal("missing CID V2 handler")
				}
				cmd.HandleComponent(session, i, cid)
				seen := map[string]bool{}
				count := 0
				for _, c := range transport.components {
					count += checkPageComponent(t, c, seen)
				}
				if tc.command == "個人資料" && count != 32 {
					t.Errorf("profile has %d components, want 32", count)
				}
				if tc.command == "個人資料" || tc.route == "erogs" {
					legends := 0
					for _, container := range transport.components {
						for _, child := range container.Components {
							legends += strings.Count(child.Content, commands.GameFlagsLegend)
						}
					}
					if legends != 1 {
						t.Errorf("got %d game status legends, want 1", legends)
					}
				}
				if count > 40 {
					t.Errorf("message has %d components", count)
				}
				for _, target := range []int{1, total - 2, total} {
					if !seen[discord.MakePageCIDV2(tc.command, tc.route, target, key, false)] {
						t.Errorf("missing page %d for %s", target, id)
					}
				}
			})
		}
	}
}

type pageComponent struct {
	Content    string
	CustomID   string `json:"custom_id"`
	Components []pageComponent
	Accessory  *pageComponent
}

func checkPageComponent(t *testing.T, c pageComponent, seen map[string]bool) int {
	t.Helper()
	count := 1
	if c.CustomID != "" {
		if seen[c.CustomID] {
			t.Errorf("duplicate ID %q", c.CustomID)
		}
		seen[c.CustomID] = true
	}
	for _, child := range c.Components {
		count += checkPageComponent(t, child, seen)
	}
	if c.Accessory != nil {
		count += checkPageComponent(t, *c.Accessory, seen)
	}
	return count
}

type pageTransport struct {
	components []pageComponent
}

func (tr *pageTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	if r.Method == http.MethodPatch {
		var edit struct{ Components []pageComponent }
		if err := json.NewDecoder(r.Body).Decode(&edit); err != nil {
			return nil, err
		}
		tr.components = edit.Components
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
}

func seedPageCache(key string, n int) {
	games := make([]erogs.GameList, n)
	users := make([]db.UserGame, n)
	people := make([]erogs.CreatorList, n)
	brand := &erogs.Brand{}
	creator := &erogs.Creator{}
	singer := &erogs.Singer{}
	initPageRows(&brand.GameList, n)
	initPageRows(&creator.Games, n)
	initPageRows(&singer.MusicInfo, n)
	producer := &vndb.ProducerSearchResponse{}
	producer.Producer.Results = []vndb.ProducerSearchProducerResponse{{Name: "test"}}
	producer.Vn.Results = make([]vndb.ProducerSearchVnResponse, n)
	vns := make([]vndb.GetVnIDUseListResponse, n)
	characters := make([]vndb.CharacterSearchResponse, n)
	music := make([]erogs.MusicList, n)
	announcements := make([]db.Announcement, n)
	for i := range games {
		name := strconv.Itoa(i + 1)
		vns[i] = vndb.GetVnIDUseListResponse{ID: "v" + name, Title: name}
		producer.Vn.Results[i] = vndb.ProducerSearchVnResponse{ID: "v" + name, Title: name}
		characters[i] = vndb.CharacterSearchResponse{ID: "c" + name, Name: name}
		music[i] = erogs.MusicList{ID: i + 1, Name: name}
		announcements[i] = db.Announcement{ID: i + 1, Title: name}
		brand.GameList[i].ID, brand.GameList[i].GameName = i+1, name
		creator.Games[i].ID, creator.Games[i].Gamename = i+1, name
		singer.MusicInfo[i].MusicID, singer.MusicInfo[i].MusicName = i+1, name
		// 提供 DMM 編號，避免遊戲、品牌和創作者列表查詢備援圖片資料庫。
		games[i] = erogs.GameList{ID: i + 1, Name: name, DMM: "test"}
		brand.GameList[i].DMM = "test"
		creator.Games[i].DMM = "test"
		people[i] = erogs.CreatorList{ID: i + 1, Name: name}
		users[i].GameErogs = &db.GameErogs{Name: name}
	}

	cache.CIDV2Store.Set(key, key)
	cache.UserInfoCache.Set(key, user.UserInfo{UserGames: users})
	cache.AnnouncementListStore.Set(key, announcements)
	cache.ErogsGameListStore.Set(key, games)
	cache.VndbGameListStore.Set(key, vns)
	cache.ErogsBrandStore.Set(key, brand)
	cache.VndbBrandStore.Set(key, producer)
	cache.ErogsCreatorListStore.Set(key, people)
	cache.ErogsCreatorStore.Set(key, creator)
	cache.ErogsSingerListStore.Set(key, people)
	cache.ErogsSingerStore.Set(key, singer)
	cache.VndbCharacterListStore.Set(key, characters)
	cache.ErogsMusicListStore.Set(key, music)
}

// 讓 Go 推斷 provider 內匿名 struct 的型別。
func initPageRows[T any](rows *[]T, n int) {
	*rows = make([]T, n)
}
