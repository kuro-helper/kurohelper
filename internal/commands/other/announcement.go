package other

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"kurohelper"
	"kurohelper/internal/cache"
	"kurohelper/internal/commands"
	"kurohelper/internal/discord"
	"kurohelper/internal/executor"
	kurohelperdb "kurohelperservice/db"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	announcementCommandName  = "公告"
	announcementListRoute    = "list"
	announcementItemsPerPage = 5
)

var announcementColor = 0xF19483

type Announcement struct{}

func (a *Announcement) Definition() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Name:        announcementCommandName,
		Description: "查看公告與詳細內容",
	}
}

func (a *Announcement) Handler(s *discordgo.Session, i *discordgo.InteractionCreate) {
	a.HandleComponent(s, i, nil)
}

func (a *Announcement) HandleComponent(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	if cid == nil {
		respondAnnouncementList(s, i)
		return
	}

	switch cid.GetBehaviorID() {
	case discord.PageBehavior:
		pageCID, err := cid.ToPageCIDV2()
		if err != nil {
			executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
			return
		}
		executor.ChangePage(s, i, pageCID, cache.AnnouncementListStore, buildAnnouncementListComponents)
	case discord.SelectMenuBehavior:
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseDeferredMessageUpdate,
		})
		respondAnnouncementDetail(s, i, cid)
	case discord.BackToHomeBehavior:
		executor.BackToHome(s, i, cid.ToBackToHomeCIDV2(), cache.AnnouncementListStore, buildAnnouncementListComponents)
	default:
		executor.HandleErrorV2(kurohelper.ErrCIDBehaviorMismatch, s, i, discord.InteractionRespondEditComplex)
	}
}

func respondAnnouncementList(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	}); err != nil {
		return
	}

	list, err := kurohelperdb.GetAllAnnouncements(kurohelperdb.Dbs)
	if err != nil {
		executor.HandleErrorV2(err, s, i, discord.WebhookEditRespond)
		return
	}

	cacheID := uuid.New().String()
	cache.AnnouncementListStore.Set(cacheID, list)
	cache.CIDV2Store.Set(cacheID, cacheID)

	components, err := buildAnnouncementListComponents(list, 1, cacheID)
	if err != nil {
		executor.HandleErrorV2(err, s, i, discord.WebhookEditRespond)
		return
	}
	discord.WebhookEditRespond(s, i, components)
}

func respondAnnouncementDetail(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	selectMenuCID := cid.ToSelectMenuCIDV2()
	id, err := strconv.Atoi(selectMenuCID.Value)
	if err != nil || id <= 0 {
		executor.HandleErrorV2(fmt.Errorf("announcement: invalid id"), s, i, discord.InteractionRespondEditComplex)
		return
	}

	discord.WebhookEditRespond(s, i, []discordgo.MessageComponent{
		discordgo.Container{
			Components: []discordgo.MessageComponent{
				discordgo.TextDisplay{Content: "# ⌛ 正在載入,請稍候..."},
			},
		},
	})

	item, err := announcementFromListCache(selectMenuCID.CacheID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			discord.InteractionRespondEditComplex(s, i, discord.MakeErrorComponentV2("找不到該公告（可能已被刪除）"))
			return
		}
		executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
		return
	}

	components, err := buildAnnouncementDetailComponents(item, selectMenuCID.CacheID)
	if err != nil {
		executor.HandleErrorV2(err, s, i, discord.InteractionRespondEditComplex)
		return
	}
	discord.InteractionRespondEditComplex(s, i, components)
}

func announcementFromListCache(cacheID string, id int) (kurohelperdb.Announcement, error) {
	listCacheKey, err := cache.CIDV2Store.Get(cacheID)
	if err == nil {
		list, listErr := cache.AnnouncementListStore.Get(listCacheKey)
		if listErr == nil {
			for _, item := range list {
				if item.ID == id {
					return item, nil
				}
			}
		}
	}

	return kurohelperdb.GetAnnouncementByID(kurohelperdb.Dbs, id)
}

func buildAnnouncementListComponents(list []kurohelperdb.Announcement, currentPage int, cacheID string) ([]discordgo.MessageComponent, error) {
	if len(list) == 0 {
		return []discordgo.MessageComponent{
			discordgo.Container{
				AccentColor: &announcementColor,
				Components: []discordgo.MessageComponent{
					discordgo.TextDisplay{Content: "# 公告列表\n目前沒有公告"},
				},
			},
		}, nil
	}

	totalItems := len(list)
	totalPages := (totalItems + announcementItemsPerPage - 1) / announcementItemsPerPage
	if currentPage < 1 {
		currentPage = 1
	}
	if currentPage > totalPages {
		currentPage = totalPages
	}

	start := (currentPage - 1) * announcementItemsPerPage
	end := min(start+announcementItemsPerPage, totalItems)
	shown := list[start:end]

	divider := true
	containerComponents := []discordgo.MessageComponent{
		discordgo.TextDisplay{Content: fmt.Sprintf("# 公告列表\n共 **%d** 則", totalItems)},
		discordgo.Separator{Divider: &divider},
	}

	menuItems := make([]discord.SelectMenuItem, 0, len(shown))
	for idx, item := range shown {
		itemContent := fmt.Sprintf("**%d. [%s]** %s\n📅 %s",
			start+idx+1,
			item.Category,
			item.Title,
			item.CreatedAt.Local().Format("2006/01/02"),
		)

		thumbURL := optionalURL(item.Thumbnail)
		if thumbURL == "" {
			thumbURL = commands.PlaceholderImageURL
		}
		containerComponents = append(containerComponents, discordgo.Section{
			Components: []discordgo.MessageComponent{
				discordgo.TextDisplay{Content: itemContent},
			},
			Accessory: &discordgo.Thumbnail{
				Media: discordgo.UnfurledMediaItem{URL: thumbURL},
			},
		})

		menuItems = append(menuItems, discord.SelectMenuItem{
			Title: fmt.Sprintf("[%s] %s", item.Category, item.Title),
			ID:    strconv.Itoa(item.ID),
		})
	}

	pageComponents, err := discord.MakeChangePageComponent(announcementCommandName, announcementListRoute, currentPage, totalPages, cacheID)
	if err != nil {
		return nil, err
	}

	containerComponents = append(containerComponents,
		discordgo.Separator{Divider: &divider},
		discord.MakeSelectMenuComponent(
			menuItems,
			announcementCommandName,
			announcementListRoute,
			cacheID,
			"選擇公告查看詳細",
		),
		pageComponents,
	)

	return []discordgo.MessageComponent{
		discordgo.Container{
			AccentColor: &announcementColor,
			Components:  containerComponents,
		},
	}, nil
}

func buildAnnouncementDetailComponents(item kurohelperdb.Announcement, cacheID string) ([]discordgo.MessageComponent, error) {
	content := kurohelper.TruncateRunes(strings.TrimSpace(item.Content), 3500)

	fullContent := fmt.Sprintf("**分類**\n%s\n\n**發布日期**\n%s\n\n**內容**\n%s",
		item.Category,
		item.CreatedAt.Local().Format("2006/01/02"),
		content,
	)

	divider := true
	thumbURL := optionalURL(item.Thumbnail)
	if thumbURL == "" {
		thumbURL = commands.PlaceholderImageURL
	}

	containerComponents := []discordgo.MessageComponent{
		discordgo.TextDisplay{Content: fmt.Sprintf("# %s", item.Title)},
		discordgo.Separator{Divider: &divider},
		discordgo.Section{
			Components: []discordgo.MessageComponent{
				discordgo.TextDisplay{Content: fullContent},
			},
			Accessory: &discordgo.Thumbnail{
				Media: discordgo.UnfurledMediaItem{URL: thumbURL},
			},
		},
	}

	if imageURL := optionalURL(item.Image); imageURL != "" {
		containerComponents = append(containerComponents,
			discordgo.Separator{Divider: &divider},
			discordgo.MediaGallery{
				Items: []discordgo.MediaGalleryItem{
					{Media: discordgo.UnfurledMediaItem{URL: imageURL}},
				},
			},
		)
	}

	containerComponents = append(containerComponents,
		discordgo.Separator{Divider: &divider},
		discord.MakeBackToHomeComponent(announcementCommandName, announcementListRoute, cacheID),
	)

	return []discordgo.MessageComponent{
		discordgo.Container{
			AccentColor: &announcementColor,
			Components:  containerComponents,
		},
	}, nil
}

func optionalURL(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}
