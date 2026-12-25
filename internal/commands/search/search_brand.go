package search

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"kurohelper"
	"kurohelper/internal/cache"
	"kurohelper/internal/commands"
	"kurohelper/internal/discord"
	"kurohelper/internal/executor"
	"kurohelper/internal/store"
	"kurohelperservice"
	kurohelperdb "kurohelperservice/db"
	"kurohelperservice/provider/erogs"
	"kurohelperservice/provider/vndb"

	"github.com/bwmarrin/discordgo"
)

const (
	searchBrandItemsPerPage  = 5
	searchBrandCommandName   = "查詢公司品牌"
	searchBrandVNDBRouteKey  = "vndb"
	searchBrandErogsRouteKey = "erogs"
)

var (
	searchBrandColor = 0x00AA90
)

type SearchBrand struct{}

func (sb *SearchBrand) Definition() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Name:        "查詢公司品牌",
		Description: "根據關鍵字查詢公司品牌資料(VNDB, 批評空間)",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:         discordgo.ApplicationCommandOptionString,
				Name:         "keyword",
				Description:  "關鍵字",
				Autocomplete: true,
				Required:     true,
			},
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "查詢資料庫選項",
				Description: "選擇查詢的資料庫",
				Required:    false,
				Choices: []*discordgo.ApplicationCommandOptionChoice{
					{
						Name:  "VNDB",
						Value: "1",
					},
					{
						Name:  "erogamescape",
						Value: "2",
					},
				},
			},
		},
	}
}

func (sb *SearchBrand) Handler(s *discordgo.Session, i *discordgo.InteractionCreate) {
	sb.HandleComponent(s, i, nil)
}

// 查詢公司品牌Handler(新版API)
func (sb *SearchBrand) HandleComponent(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	if cid == nil {
		optDB, err := discord.GetOptions(i, "查詢資料庫選項")
		if err != nil && errors.Is(err, kurohelper.ErrOptionTranslateFail) {
			executor.HandleError(err, s, i)
			return
		}
		switch optDB {
		case "1":
			executor.SearchList(s, i, cache.VndbBrandStore, "vndb查詢公司品牌", func() (*vndb.ProducerSearchResponse, error) {
				keyword, err := discord.GetOptions(i, "keyword")
				if err != nil {
					return nil, err
				}
				return vndb.GetProducerByFuzzy(keyword, "")
			}, buildSearchBrandComponents)
		case "2":
			erogsSearchBrandV2(s, i)
		default:
			// 預設走批評空間
			erogsSearchBrandV2(s, i)
		}
	} else {
		// 選擇不同行為的進入點
		switch (switchMode{cid.GetRouteKey(), cid.GetBehaviorID()}) {
		case switchMode{searchBrandVNDBRouteKey, discord.PageBehavior}:
			vndbSearchBrandWithCIDV2(s, i, cid)
		case switchMode{searchBrandVNDBRouteKey, discord.SelectMenuBehavior}:
			s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseDeferredMessageUpdate,
			})
			vndbSearchBrandWithSelectMenuCIDV2(s, i, cid)
		case switchMode{searchBrandVNDBRouteKey, discord.BackToHomeBehavior}:
			executor.BackToHome(s, i, cid.ToBackToHomeCIDV2(), cache.VndbBrandStore, buildSearchBrandComponents)
		case switchMode{searchBrandErogsRouteKey, discord.PageBehavior}:
			erogsSearchBrandWithCIDV2(s, i, cid)
		case switchMode{searchBrandErogsRouteKey, discord.SelectMenuBehavior}:
			s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseDeferredMessageUpdate,
			})
			erogsSearchGameWithSelectMenuCIDV2(s, i, cid, searchBrandCommandName, searchBrandErogsRouteKey)
		case switchMode{searchBrandErogsRouteKey, discord.BackToHomeBehavior}:
			executor.BackToHome(s, i, cid.ToBackToHomeCIDV2(), cache.ErogsBrandStore, func(cacheValue *erogs.Brand, page int, cacheID string) ([]discordgo.MessageComponent, error) {
				statusMap, inWishMap, err := commands.LoadGameStateMaps(discord.GetUserID(i))
				if err != nil {
					return nil, err
				}
				return buildSearchBrandErogsComponents(cacheValue, page, cacheID, statusMap, inWishMap)
			})
		default:
			executor.HandleErrorV2(kurohelper.ErrCIDBehaviorMismatch, s, i, discord.InteractionRespondEditComplex)
			return
		}
	}
}

func (sb *SearchBrand) Autocomplete(s *discordgo.Session, i *discordgo.InteractionCreate) {
	choices, err := executor.GetAutocomplete(s, i, erogs.BrandsName, erogs.BrandInvertedIndex)
	if err != nil {
		slog.Warn(err.Error())
		return
	}

	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{
			Choices: choices,
		},
	})
}

// vndbSearchBrandWithCIDV2 查詢公司品牌(有CID版本)，目前只有翻頁事件
func vndbSearchBrandWithCIDV2(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	pageCID, err := cid.ToPageCIDV2()
	if err != nil {
		executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
		return
	}
	executor.ChangePage(s, i, pageCID, cache.VndbBrandStore, buildSearchBrandComponents)
}

// 產生查詢公司品牌的Components
func buildSearchBrandComponents(res *vndb.ProducerSearchResponse, currentPage int, cacheID string) ([]discordgo.MessageComponent, error) {
	producerName := res.Producer.Results[0].Name
	totalItems := len(res.Vn.Results)
	totalPages := (totalItems + searchBrandItemsPerPage - 1) / searchBrandItemsPerPage

	divider := true
	containerComponents := []discordgo.MessageComponent{
		discordgo.TextDisplay{
			Content: fmt.Sprintf("# %s\n遊戲筆數: **%d**\n⭐: vndb分數 📊:投票人數 🕒: 遊玩時間(小時)", producerName, totalItems),
		},
		discordgo.Separator{Divider: &divider},
	}

	// 計算當前頁的範圍
	start := (currentPage - 1) * searchBrandItemsPerPage
	end := min(start+searchBrandItemsPerPage, totalItems)
	pagedResults := res.Vn.Results[start:end]

	brandMenuItems := []discord.SelectMenuItem{}

	// 產生遊戲組件
	for idx, item := range pagedResults {
		itemNum := start + idx + 1
		title := item.Title
		if strings.TrimSpace(item.Alttitle) != "" {
			title = item.Alttitle
		}
		hours := item.LengthMinutes / 60
		itemContent := fmt.Sprintf("**%d. %s**\n⭐**%.1f**/📊**%d**/🕒**%02d**", itemNum, title, item.Rating, item.Votecount, hours)

		if strings.TrimSpace(item.Image.Thumbnail) == "" {
			containerComponents = append(containerComponents, discordgo.Section{
				Components: []discordgo.MessageComponent{
					discordgo.TextDisplay{
						Content: itemContent,
					},
				},
				Accessory: &discordgo.Thumbnail{
					Media: discordgo.UnfurledMediaItem{
						URL: commands.PlaceholderImageURL,
					},
				},
			})
		} else {
			containerComponents = append(containerComponents, discordgo.Section{
				Components: []discordgo.MessageComponent{
					discordgo.TextDisplay{
						Content: itemContent,
					},
				},
				Accessory: &discordgo.Thumbnail{
					Media: discordgo.UnfurledMediaItem{
						URL: item.Image.Thumbnail,
					},
				},
			})
		}

		brandMenuItems = append(brandMenuItems, discord.SelectMenuItem{
			Title: title,
			ID:    item.ID,
		})
	}

	// 產生選單組件
	selectMenuComponents := discord.MakeSelectMenuComponent(brandMenuItems, searchBrandCommandName, searchBrandVNDBRouteKey, cacheID, "選擇遊戲查看詳細")

	// 產生翻頁組件
	pageComponents, err := discord.MakeChangePageComponent(searchBrandCommandName, searchBrandVNDBRouteKey, currentPage, totalPages, cacheID)
	if err != nil {
		return nil, err
	} else {
		containerComponents = append(containerComponents,
			discordgo.Separator{Divider: &divider},
			selectMenuComponents,
			pageComponents,
		)
	}

	// 組成完整組件回傳
	return []discordgo.MessageComponent{
		discordgo.Container{
			AccentColor: &searchBrandColor,
			Components:  containerComponents,
		},
	}, nil
}

func vndbSearchBrandWithSelectMenuCIDV2(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	if cid.GetBehaviorID() != discord.SelectMenuBehavior {
		executor.HandleErrorV2(errors.New("handlers: cid behavior id error"), s, i, discord.InteractionRespondEditComplex)
		return
	}

	selectMenuCID := cid.ToSelectMenuCIDV2()

	// 檢查 CID 快取是否存在
	if _, err := cache.CIDV2Store.Get(selectMenuCID.CacheID); err != nil {
		executor.HandleErrorV2(kurohelperservice.ErrCacheLost, s, i, discord.InteractionRespondEditComplex)
		return
	}

	discord.WebhookEditRespond(s, i, []discordgo.MessageComponent{
		discordgo.Container{
			Components: []discordgo.MessageComponent{
				discordgo.TextDisplay{
					Content: "# ⌛ 正在跳轉,請稍候...",
				},
			},
		},
	})

	// 嘗試從快取取得單一遊戲資料
	res, err := cache.VndbGameStore.Get(selectMenuCID.Value)
	if err != nil {
		if errors.Is(err, kurohelperservice.ErrCacheLost) {
			slog.Info("vndb搜尋遊戲", "vnID", selectMenuCID.Value)

			res, err = vndb.GetVNByFuzzy(selectMenuCID.Value)
			if err != nil {
				executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
				return
			}

			// 將查詢結果存入快取
			cache.VndbGameStore.Set(selectMenuCID.Value, res)

		} else {
			executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
			return
		}
	}
	/* 處理回傳結構 */

	gameTitle := res.Results[0].Alttitle
	if strings.TrimSpace(gameTitle) == "" {
		gameTitle = res.Results[0].Title
	}
	brandTitle := res.Results[0].Developers[0].Original
	if strings.TrimSpace(brandTitle) != "" {
		brandTitle += fmt.Sprintf("(%s)", res.Results[0].Developers[0].Name)
	} else {
		brandTitle = res.Results[0].Developers[0].Name
	}

	// staff block
	var scenario string
	var art string
	var songs string
	var tmpAlias string
	for _, staff := range res.Results[0].Staff {
		staffName := staff.Original
		if staffName == "" {
			staffName = staff.Name
		}
		if len(staff.Aliases) > 0 {
			aliases := make([]string, 0, len(staff.Aliases))
			for _, alias := range staff.Aliases {
				if alias.IsMain {
					staffName = alias.Name
				} else {
					aliases = append(aliases, alias.Name)
				}
			}
			tmpAlias = "(" + strings.Join(aliases, ", ") + ")"
			if len(aliases) == 0 {
				tmpAlias = ""
			}
		}

		switch staff.Role {
		case "scenario":
			scenario += fmt.Sprintf("%s %s\n", staffName, tmpAlias)
		case "art":
			art += fmt.Sprintf("%s %s\n", staffName, tmpAlias)
		case "songs":
			songs += fmt.Sprintf("%s %s\n", staffName, tmpAlias)
		}
	}

	// character block

	characterMap := make(map[string]commands.CharacterData) // map[characterID]CharacterData
	for _, va := range res.Results[0].Va {
		characterName := va.Character.Original
		if characterName == "" {
			characterName = va.Character.Name
		}
		for _, vn := range va.Character.Vns {
			if vn.ID == res.Results[0].ID {
				characterMap[va.Character.ID] = commands.CharacterData{
					Name: characterName,
					Role: vn.Role,
				}
				break
			}
		}
	}

	// 將 map 轉為 slice 並排序
	characterList := make([]commands.CharacterData, 0, len(characterMap))
	for _, character := range characterMap {
		characterList = append(characterList, character)
	}
	sort.Slice(characterList, func(i, j int) bool {
		return characterList[i].Role < characterList[j].Role
	})

	// 格式化輸出
	characters := make([]string, 0, len(characterList))
	for _, character := range characterList {
		characters = append(characters, fmt.Sprintf("**%s** (%s)", character.Name, vndb.Role[character.Role]))
	}

	// relations block
	relationsGame := make([]string, 0, len(res.Results[0].Relations))
	for _, rg := range res.Results[0].Relations {
		titleName := ""
		for _, title := range rg.Titles {
			if title.Main {
				titleName = title.Title
			}
		}
		relationsGame = append(relationsGame, fmt.Sprintf("%s(%s)", titleName, rg.ID))
	}
	relationsGameDisplay := strings.Join(relationsGame, ", ")
	if strings.TrimSpace(relationsGameDisplay) == "" {
		relationsGameDisplay = "無"
	}

	// 過濾色情/暴力圖片
	imageURL := res.Results[0].Image.Url
	if res.Results[0].Image.Sexual >= 1 || res.Results[0].Image.Violence >= 1 {
		imageURL = ""
		slog.Info("封面已過濾圖片顯示", "gameTitle", gameTitle, "guildID", i.GuildID)
	} else {
		// 檢查是否允許顯示圖片
		if i.GuildID != "" {
			// guild
			if _, ok := store.DiscordAllowList[i.GuildID]; !ok {
				imageURL = ""
			}
		} else {
			// DM
			userID := discord.GetUserID(i)
			if _, ok := store.DiscordAllowList[userID]; !ok {
				imageURL = ""
			}
		}
	}

	// 構建 Components V2 格式 - 將所有內容合併到一個 Section
	divider := true
	contentParts := []string{}

	// 品牌(公司)名稱
	if strings.TrimSpace(brandTitle) != "" {
		contentParts = append(contentParts, fmt.Sprintf("**品牌(公司)名稱**\n%s", brandTitle))
	}

	// 劇本
	if strings.TrimSpace(scenario) != "" {
		contentParts = append(contentParts, fmt.Sprintf("**劇本**\n%s", strings.TrimSpace(scenario)))
	}

	// 美術
	if strings.TrimSpace(art) != "" {
		contentParts = append(contentParts, fmt.Sprintf("**美術**\n%s", strings.TrimSpace(art)))
	}

	// 音樂
	if strings.TrimSpace(songs) != "" {
		contentParts = append(contentParts, fmt.Sprintf("**音樂**\n%s", strings.TrimSpace(songs)))
	}

	// 評價和遊玩時數
	evaluationText := fmt.Sprintf("**評價(平均/貝式平均/樣本數)**\n%.1f/%.1f/%d", res.Results[0].Average, res.Results[0].Rating, res.Results[0].Votecount)
	playtimeText := fmt.Sprintf("**平均遊玩時數/樣本數**\n%d(H)/%d", res.Results[0].LengthMinutes/60, res.Results[0].LengthVotes)
	contentParts = append(contentParts, evaluationText, playtimeText)

	// 角色列表
	if len(characters) > 0 {
		contentParts = append(contentParts, fmt.Sprintf("**角色列表**\n%s", strings.Join(characters, " / ")))
	}

	// 相關遊戲
	contentParts = append(contentParts, fmt.Sprintf("**相關遊戲**\n%s", relationsGameDisplay))

	// 合併所有內容
	fullContent := strings.Join(contentParts, "\n\n")

	// 構建單一 Section，包含所有內容
	section := discordgo.Section{
		Components: []discordgo.MessageComponent{
			discordgo.TextDisplay{
				Content: fullContent,
			},
		},
	}

	// 如果有圖片，使用真實圖片；沒有圖片則使用占位符
	thumbnailURL := imageURL
	if strings.TrimSpace(thumbnailURL) == "" {
		thumbnailURL = commands.PlaceholderImageURL
	}

	section.Accessory = &discordgo.Thumbnail{
		Media: discordgo.UnfurledMediaItem{
			URL: thumbnailURL,
		},
	}

	containerComponents := []discordgo.MessageComponent{
		discordgo.TextDisplay{
			Content: fmt.Sprintf("# %s", gameTitle),
		},
		discordgo.Separator{Divider: &divider},
		section,
		discordgo.Separator{Divider: &divider},
		discord.MakeBackToHomeComponent(searchBrandCommandName, searchBrandVNDBRouteKey, selectMenuCID.CacheID),
	}

	components := []discordgo.MessageComponent{
		discordgo.Container{
			AccentColor: &searchBrandColor,
			Components:  containerComponents,
		},
	}

	discord.InteractionRespondEditComplex(s, i, components)
}

// 批評空間

func erogsSearchBrandV2(s *discordgo.Session, i *discordgo.InteractionCreate) {
	executor.SearchList(s, i, cache.ErogsBrandStore, "erogs查詢公司品牌", func() (*erogs.Brand, error) {
		keyword, err := discord.GetOptions(i, "keyword")
		if err != nil {
			return nil, err
		}
		return erogs.SearchBrandByKeyword([]string{keyword})
	}, func(cacheValue *erogs.Brand, page int, cacheID string) ([]discordgo.MessageComponent, error) {
		statusMap, inWishMap, err := commands.LoadGameStateMaps(discord.GetUserID(i))
		if err != nil {
			return nil, err
		}
		return buildSearchBrandErogsComponents(cacheValue, page, cacheID, statusMap, inWishMap)
	})
}

func erogsSearchBrandWithCIDV2(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	pageCID, err := cid.ToPageCIDV2()
	if err != nil {
		executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
		return
	}
	executor.ChangePage(s, i, pageCID, cache.ErogsBrandStore, func(cacheValue *erogs.Brand, page int, cacheID string) ([]discordgo.MessageComponent, error) {
		statusMap, inWishMap, err := commands.LoadGameStateMaps(discord.GetUserID(i))
		if err != nil {
			return nil, err
		}
		return buildSearchBrandErogsComponents(cacheValue, page, cacheID, statusMap, inWishMap)
	})
}

func buildSearchBrandErogsComponents(res *erogs.Brand, currentPage int, cacheID string, statusMap map[int]kurohelperdb.UserGameStatus, inWishMap map[int]struct{}) ([]discordgo.MessageComponent, error) {
	if statusMap == nil {
		statusMap = make(map[int]kurohelperdb.UserGameStatus)
	}
	if inWishMap == nil {
		inWishMap = make(map[int]struct{})
	}
	totalItems := len(res.GameList)
	totalPages := (totalItems + searchBrandItemsPerPage - 1) / searchBrandItemsPerPage

	// 品牌標題（解散時加註）、官網／Twitter 連結
	brandTitle := res.BrandName
	if res.Lost {
		brandTitle += " (解散)"
	}
	linkLine := ""
	if strings.TrimSpace(res.URL) != "" {
		linkLine += fmt.Sprintf("[官網](%s) ", res.URL)
	}
	if strings.TrimSpace(res.Twitter) != "" {
		linkLine += fmt.Sprintf("[Twitter](https://x.com/%s) ", res.Twitter)
	}
	linkSection := ""
	if linkLine != "" {
		linkSection = linkLine + "\n"
	}
	headerContent := fmt.Sprintf("# %s\n%s遊戲筆數: **%d**\n%s\n⭐: 批評空間分數(中位數/樣本差) 📊:投票人數 📅: 發售日期", brandTitle, linkSection, totalItems, commands.GameFlagsLegend)

	divider := true
	containerComponents := []discordgo.MessageComponent{
		discordgo.TextDisplay{
			Content: headerContent,
		},
		discordgo.Separator{Divider: &divider},
	}

	// 計算當前頁的範圍
	start := (currentPage - 1) * searchBrandItemsPerPage
	end := min(start+searchBrandItemsPerPage, totalItems)
	pagedResults := res.GameList[start:end]

	brandMenuItems := []discord.SelectMenuItem{}

	// 產生遊戲組件
	for idx, item := range pagedResults {
		itemNum := start + idx + 1
		status := statusMap[item.ID]
		_, inWish := inWishMap[item.ID]
		statusSuffix := commands.FormatGameFlags(status, inWish)
		if statusSuffix != "" {
			statusSuffix = " " + statusSuffix
		}
		itemContent := fmt.Sprintf("**%d. %s%s**\n⭐**%d/%d** / 📊**%d** / 📅**%s** (%s)", itemNum, item.GameName, statusSuffix, item.Median, item.Stdev, item.Count2, item.SellDay, item.Model)

		thumbnailURL := erogsGameImageURL(item.ID, item.DMM)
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

		brandMenuItems = append(brandMenuItems, discord.SelectMenuItem{
			Title: item.GameName + " (" + item.Category + ")",
			ID:    "e" + strconv.Itoa(item.ID),
		})
	}

	// 產生選單組件
	selectMenuComponents := discord.MakeSelectMenuComponent(brandMenuItems, searchBrandCommandName, searchBrandErogsRouteKey, cacheID, "選擇遊戲查看詳細")

	// 產生翻頁組件
	pageComponents, err := discord.MakeChangePageComponent(searchBrandCommandName, searchBrandErogsRouteKey, currentPage, totalPages, cacheID)
	if err != nil {
		return nil, err
	} else {
		containerComponents = append(containerComponents,
			discordgo.Separator{Divider: &divider},
			selectMenuComponents,
			pageComponents,
		)
	}

	// 組成完整組件回傳
	return []discordgo.MessageComponent{
		discordgo.Container{
			AccentColor: &searchBrandColor,
			Components:  containerComponents,
		},
	}, nil
}
