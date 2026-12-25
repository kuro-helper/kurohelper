package user

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"

	kurohelperdb "kurohelperservice/db"
	"kurohelperservice/provider/erogs"

	"kurohelper"
	"kurohelper/internal/cache"
	"kurohelper/internal/commands"
	"kurohelper/internal/discord"
	"kurohelper/internal/executor"
	"kurohelper/internal/store"
	"kurohelperservice/usecase/usergame"
)

type AddHasPlayed struct{}

type addHasPlayedCacheData struct {
	Game             kurohelperdb.GameErogs
	CompleteDateText *string
}

const addHasPlayedCommandName = "加已玩"

func (a *AddHasPlayed) Definition() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Name:        "加已玩",
		Description: "把遊戲加到已玩(ErogameScape)",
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
				Name:        "complete_date",
				Description: "遊玩結束日期",
				Required:    false,
			},
		},
	}
}

func (a *AddHasPlayed) Handler(s *discordgo.Session, i *discordgo.InteractionCreate) {
	a.HandleComponent(s, i, nil)
}

func (a *AddHasPlayed) HandleComponent(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Flags: discordgo.MessageFlagsEphemeral,
		},
	})

	if cid != nil {
		if cid.GetBehaviorID() != discord.UserDataOperationBehavior {
			executor.HandleError(kurohelper.ErrCIDBehaviorMismatch, s, i)
			return
		}
		userDataCID, err := cid.ToUserDataOperationCIDV2()
		if err != nil {
			executor.HandleError(err, s, i)
			return
		}

		// get cache
		cacheValue, err := cache.UserInfoCache.Get(userDataCID.CacheID)
		if err != nil {
			executor.HandleError(err, s, i)
			return
		}
		cacheData := cacheValue.(addHasPlayedCacheData)
		res := &cacheData.Game

		var completeDate *time.Time
		if cacheData.CompleteDateText != nil {
			t, err := kurohelper.ParseYYYYMMDD(*cacheData.CompleteDateText)
			if err != nil {
				executor.HandleError(err, s, i)
				return
			}
			completeDate = &t
		}

		userID := discord.GetUserID(i)
		userName := discord.GetUsername(i)
		if strings.TrimSpace(userID) != "" && strings.TrimSpace(userName) != "" {
			err := usergame.AddHasPlayed(kurohelperdb.Dbs, usergame.DiscordUser{ID: userID, Name: userName}, *res, completeDate)
			if err != nil {
				executor.HandleError(err, s, i)
				return
			}

			// 確保新建立的使用者有加入快取
			if _, ok := store.UserStore[userID]; !ok {
				store.UserStore[userID] = struct{}{}
			}

			embed := &discordgo.MessageEmbed{
				Title: "加入成功！",
				Color: 0x7BA23F,
			}
			discord.InteractionEmbedRespondForSelf(s, i, embed, nil, true)
			slog.Info("加已玩成功", "使用者ID", userID, "遊戲ID", res.ID, "遊戲名稱", res.Name)
		} else { // 找不到使用者，此狀況應該會是Discord官方問題或是程式碼邏輯問題
			embed := &discordgo.MessageEmbed{
				Title: "找不到使用者！",
				Color: 0x7BA23F,
			}
			discord.InteractionEmbedRespondForSelf(s, i, embed, nil, true)
		}
	} else {
		keyword, err := discord.GetOptions(i, "keyword")
		if err != nil {
			executor.HandleError(err, s, i)
			return
		}

		completeDate, err := discord.GetOptions(i, "complete_date")
		if err != nil && !errors.Is(err, kurohelper.ErrOptionNotFound) {
			executor.HandleError(err, s, i)
			return
		}

		var t time.Time
		if completeDate != "" {
			t, err = kurohelper.ParseYYYYMMDD(completeDate)
			if err != nil {
				executor.HandleError(err, s, i)
				return
			}

			if err := usergame.ValidateCompletionDate(&t, time.Now()); err != nil {
				executor.HandleError(err, s, i)
				return
			}
		}

		res, err := usergame.FindGame(keyword)
		if err != nil {
			executor.HandleError(err, s, i)
			return
		}

		idStr := uuid.New().String()
		cacheData := addHasPlayedCacheData{
			Game: *res,
		}
		if !t.IsZero() {
			completeDateText := t.Format("20060102")
			cacheData.CompleteDateText = &completeDateText
		}
		cache.UserInfoCache.Set(idStr, cacheData)

		messageComponent := []discordgo.MessageComponent{
			discordgo.Button{
				Label:    "✅",
				Style:    discordgo.PrimaryButton,
				CustomID: discord.MakeUserDataOperationCIDV2(addHasPlayedCommandName, idStr, res.ID),
			},
		}
		actionsRow := discord.MakeActionsRow(messageComponent)

		imageURL := res.Image
		if imageURL == "" {
			imageURL = res.GameImageURL
		}
		image := commands.GenerateImage(i, imageURL)
		brandName := ""
		if res.BrandErogs != nil {
			brandName = res.BrandErogs.Name
		}
		category := res.Category
		if strings.TrimSpace(category) == "" {
			category = "未知"
		}

		embed := &discordgo.MessageEmbed{
			Author: &discordgo.MessageEmbedAuthor{
				Name: brandName,
			},
			Title: fmt.Sprintf("**%s**", res.Name),
			Color: 0x7BA23F,
			Fields: []*discordgo.MessageEmbedField{
				{
					Name:   "發行機種",
					Value:  category,
					Inline: false,
				},
				{
					Name:   "確認",
					Value:  "你確定要加入已玩嗎?",
					Inline: false,
				},
			},
			Image: image,
		}
		discord.InteractionEmbedRespondForSelf(s, i, embed, actionsRow, true)
	}
}

func (a *AddHasPlayed) Autocomplete(s *discordgo.Session, i *discordgo.InteractionCreate) {
	choices, err := executor.GetAutocomplete(s, i, erogs.GamesName, erogs.GameInvertedIndex)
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
