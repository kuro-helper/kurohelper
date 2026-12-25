package search

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"

	"kurohelper"
	"kurohelper/internal/cache"
	"kurohelper/internal/commands"
	"kurohelper/internal/discord"
	"kurohelper/internal/executor"
	"kurohelperservice"

	"kurohelperservice/provider/erogs"
)

const (
	searchCreatorListItemsPerPage   = 5
	searchCreatorItemsPerPage       = 5
	searchCreatorCommandName        = "查詢創作者"
	searchCreatorListRouteKey       = "list"
	searchCreatorDetailRouteKey     = "detail"
	searchCreatorGameSelectRouteKey = "game_select" // 從創作者詳情選遊戲跳轉，回到上一頁用 detail
)

var searchCreatorColor = 0xF8F8DF

type SearchCreator struct{}

func (sc *SearchCreator) Definition() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Name:        "查詢創作者",
		Description: "根據關鍵字查詢創作者資料(批評空間)",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "keyword",
				Description: "關鍵字",
				Required:    true,
			},
		},
	}
}

func (sc *SearchCreator) Handler(s *discordgo.Session, i *discordgo.InteractionCreate) {
	sc.HandleComponent(s, i, nil)
}

func (sc *SearchCreator) HandleComponent(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	if cid == nil {
		executor.SearchList(s, i, cache.ErogsCreatorListStore, "erogs查詢創作者列表", func() ([]erogs.CreatorList, error) {
			keyword, err := discord.GetOptions(i, "keyword")
			if err != nil {
				return nil, err
			}
			return erogs.SearchCreatorListByKeyword([]string{keyword, kurohelperservice.ZhTwToJp(keyword)})
		}, buildSearchCreatorListComponents)
	} else {
		routeKey, behaviorID := cid.GetRouteKey(), cid.GetBehaviorID()
		switch {
		case routeKey == searchCreatorGameSelectRouteKey && behaviorID == discord.SelectMenuBehavior:
			s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseDeferredMessageUpdate,
			})
			erogsSearchGameWithSelectMenuCIDV2(s, i, cid, searchCreatorCommandName, searchCreatorDetailRouteKey)
		case routeKey == searchCreatorDetailRouteKey && behaviorID == discord.BackToHomeBehavior:
			executor.BackToHome(s, i, cid.ToBackToHomeCIDV2(), cache.ErogsCreatorStore, buildSearchCreatorDetailComponents)
		case behaviorID == discord.PageBehavior:
			if routeKey == searchCreatorDetailRouteKey {
				erogsSearchCreatorDetailWithCIDV2(s, i, cid)
			} else {
				erogsSearchCreatorListWithCIDV2(s, i, cid)
			}
		case behaviorID == discord.DetailBtnBehavior:
			s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseDeferredMessageUpdate,
			})
			erogsSearchCreatorWithSelectMenuCIDV2(s, i, cid)
		case behaviorID == discord.BackToHomeBehavior:
			executor.BackToHome(s, i, cid.ToBackToHomeCIDV2(), cache.ErogsCreatorListStore, buildSearchCreatorListComponents)
		default:
			executor.HandleErrorV2(kurohelper.ErrCIDBehaviorMismatch, s, i, discord.InteractionRespondEditComplex)
		}
	}
}

// erogsSearchCreatorListWithCIDV2 創作者列表翻頁
func erogsSearchCreatorListWithCIDV2(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	pageCID, err := cid.ToPageCIDV2()
	if err != nil {
		executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
		return
	}
	executor.ChangePage(s, i, pageCID, cache.ErogsCreatorListStore, buildSearchCreatorListComponents)
}

// erogsSearchCreatorDetailWithCIDV2 創作者詳情歷代作品翻頁（僅詳情，與列表完全無關）
func erogsSearchCreatorDetailWithCIDV2(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	pageCID, err := cid.ToPageCIDV2()
	if err != nil {
		executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
		return
	}
	executor.ChangePage(s, i, pageCID, cache.ErogsCreatorStore, buildSearchCreatorDetailComponents)
}

// erogsSearchCreatorWithSelectMenuCIDV2 以 CID 的 value 作為查詢 id 顯示創作者詳情（選單或按鈕「查看詳情」進入，統一取 cid value）
func erogsSearchCreatorWithSelectMenuCIDV2(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	detailCID := cid.ToDetailBtnCIDV2()
	creatorKey := detailCID.Value

	discord.WebhookEditRespond(s, i, []discordgo.MessageComponent{
		discordgo.Container{
			Components: []discordgo.MessageComponent{
				discordgo.TextDisplay{
					Content: "# ⌛ 正在跳轉，請稍候...",
				},
			},
		},
	})

	res, err := cache.ErogsCreatorStore.Get(creatorKey)
	if err != nil {
		if errors.Is(err, kurohelperservice.ErrCacheLost) {
			slog.Info("erogs查詢創作者", "creatorKey", creatorKey)
			cleanStr := strings.TrimPrefix(creatorKey, "E")
			cleanStr = strings.TrimPrefix(cleanStr, "e")
			creatorID, err := strconv.Atoi(cleanStr)
			if err != nil {
				executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
				return
			}
			res, err = erogs.SearchCreatorByID(creatorID)
			if err != nil {
				executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
				return
			}
			cache.ErogsCreatorStore.Set(creatorKey, res)
		} else {
			executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
			return
		}
	}

	// 選擇後與原列表脫鉤，僅用 PageCID：cacheID 只存 creatorKey，後續翻頁完全獨立
	detailCacheID := uuid.New().String()
	cache.CIDV2Store.Set(detailCacheID, creatorKey)

	components, err := buildSearchCreatorDetailComponents(res, 1, detailCacheID)
	if err != nil {
		executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
		return
	}
	discord.InteractionRespondEditComplex(s, i, components)
}

// buildSearchCreatorDetailComponents 產生創作者詳情（歷代作品分頁）的 Components
func buildSearchCreatorDetailComponents(res *erogs.Creator, currentPage int, pageCacheID string) ([]discordgo.MessageComponent, error) {
	if res == nil {
		return nil, errors.New("handlers: creator res is nil")
	}
	games := res.Games
	sort.Slice(games, func(i, j int) bool {
		return games[i].Median > games[j].Median
	})

	totalItems := len(games)
	totalPages := (totalItems + searchCreatorItemsPerPage - 1) / searchCreatorItemsPerPage
	if totalPages == 0 {
		totalPages = 1
	}

	start := (currentPage - 1) * searchCreatorItemsPerPage
	end := min(start+searchCreatorItemsPerPage, totalItems)
	pagedGames := games[start:end]

	link := ""
	if res.TwitterUsername != "" {
		link += fmt.Sprintf("[Twitter](https://x.com/%s) ", res.TwitterUsername)
	}
	if res.Pixiv != nil {
		link += fmt.Sprintf("[Pixiv](https://www.pixiv.net/users/%d) ", *res.Pixiv)
	}

	divider := true
	countInner := 0
	for _, inner := range res.Games {
		countInner += len(inner.Shokushu)
	}
	headerContent := fmt.Sprintf("# %s\n歷代作品 **%d(%d)** 筆（遊戲評價排序）\n⭐: 批評空間分數 📊: 投票人數", res.Name, totalItems, countInner)
	if strings.TrimSpace(link) != "" {
		headerContent += "\n" + link
	}

	containerComponents := []discordgo.MessageComponent{
		discordgo.TextDisplay{
			Content: headerContent,
		},
		discordgo.Separator{Divider: &divider},
	}

	gameMenuItems := make([]discord.SelectMenuItem, 0, len(pagedGames))
	for idx, g := range pagedGames {
		shokushu := make([]string, 0, len(g.Shokushu))
		for _, s := range g.Shokushu {
			if s.Shubetu != 7 {
				shokushu = append(shokushu, fmt.Sprintf("*%s (%s)*", erogs.ShubetuMap[s.Shubetu], s.ShubetuDetailName))
			} else {
				shokushu = append(shokushu, fmt.Sprintf("*%s*", s.ShubetuDetailName))
			}
		}
		shokushuStr := strings.Join(shokushu, ", ")
		itemNum := start + idx + 1
		itemContent := fmt.Sprintf("**%d. %s** ( %s )\n⭐ **%d** / 📊 **%d** / %s", itemNum, g.Gamename, shokushuStr, g.Median, g.CountAll, g.SellDay)

		thumbnailURL := erogsGameImageURL(g.ID, g.DMM)
		if strings.TrimSpace(thumbnailURL) == "" {
			thumbnailURL = commands.PlaceholderImageURL
		}

		containerComponents = append(containerComponents, discordgo.Section{
			Components: []discordgo.MessageComponent{
				discordgo.TextDisplay{
					Content: itemContent,
				},
			},
			Accessory: &discordgo.Thumbnail{
				Media: discordgo.UnfurledMediaItem{
					URL: thumbnailURL,
				},
			},
		})
		gameMenuItems = append(gameMenuItems, discord.SelectMenuItem{
			Title: g.Gamename + " (" + g.SellDay + ")",
			ID:    "e" + strconv.Itoa(g.ID),
		})
	}

	// 與 search_game_v2 相同：選單選擇遊戲可跳轉遊戲詳情，並可回到上一頁（創作者詳情）
	selectMenuComponents := discord.MakeSelectMenuComponent(gameMenuItems, searchCreatorCommandName, searchCreatorGameSelectRouteKey, pageCacheID, "選擇遊戲查看詳細")
	containerComponents = append(containerComponents, discordgo.Separator{Divider: &divider}, selectMenuComponents)

	if totalItems > searchCreatorItemsPerPage {
		pageComponents, err := discord.MakeChangePageComponent(searchCreatorCommandName, searchCreatorDetailRouteKey, currentPage, totalPages, pageCacheID)
		if err != nil {
			return nil, err
		}
		containerComponents = append(containerComponents, discordgo.Separator{Divider: &divider}, pageComponents)
	}

	return []discordgo.MessageComponent{
		discordgo.Container{
			AccentColor: &searchCreatorColor,
			Components:  containerComponents,
		},
	}, nil
}

// buildSearchCreatorListComponents 產生創作者列表的 Components
func buildSearchCreatorListComponents(res []erogs.CreatorList, currentPage int, cacheID string) ([]discordgo.MessageComponent, error) {
	if res == nil {
		return nil, errors.New("handlers: creator list res is nil")
	}
	totalItems := len(res)
	totalPages := (totalItems + searchCreatorListItemsPerPage - 1) / searchCreatorListItemsPerPage
	if totalPages == 0 {
		totalPages = 1
	}

	divider := true
	containerComponents := []discordgo.MessageComponent{
		discordgo.TextDisplay{
			Content: fmt.Sprintf("# 創作者列表搜尋\n搜尋筆數: **%d**", totalItems),
		},
		discordgo.Separator{Divider: &divider},
	}

	start := (currentPage - 1) * searchCreatorListItemsPerPage
	end := min(start+searchCreatorListItemsPerPage, totalItems)
	pagedResults := res[start:end]

	creatorMenuItems := make([]discord.SelectMenuItem, 0, len(pagedResults))
	for idx, r := range pagedResults {
		itemNum := start + idx + 1
		containerComponents = append(containerComponents, discordgo.Section{
			Components: []discordgo.MessageComponent{
				discordgo.TextDisplay{
					Content: fmt.Sprintf("**%d. e%-5s　%s**", itemNum, strconv.Itoa(r.ID), r.Name),
				},
			},
			Accessory: discordgo.Button{
				Label:    "查看詳情",
				Style:    discordgo.PrimaryButton,
				CustomID: discord.MakeDetailBtnCIDV2(searchCreatorCommandName, searchCreatorListRouteKey, cacheID, "e"+strconv.Itoa(r.ID)),
			},
		})
		creatorMenuItems = append(creatorMenuItems, discord.SelectMenuItem{
			Title: r.Name,
			ID:    "e" + strconv.Itoa(r.ID),
		})
	}
	pageComponents, err := discord.MakeChangePageComponent(searchCreatorCommandName, searchCreatorListRouteKey, currentPage, totalPages, cacheID)
	if err != nil {
		return nil, err
	}

	containerComponents = append(containerComponents,
		discordgo.Separator{Divider: &divider},
		pageComponents,
	)

	return []discordgo.MessageComponent{
		discordgo.Container{
			AccentColor: &searchCreatorColor,
			Components:  containerComponents,
		},
	}, nil
}
