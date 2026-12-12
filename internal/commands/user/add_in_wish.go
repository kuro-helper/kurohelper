package user

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"

	kurohelperdb "kurohelperservice/db"
	"kurohelperservice/provider/erogs"

	"kurohelper/internal/cache"
	"kurohelper/internal/commands"
	kurohelpererrors "kurohelper/internal/errors"
	"kurohelper/internal/executor"
	"kurohelper/internal/store"
	"kurohelper/internal/utils"
	"kurohelperservice/usecase/usergame"
)

type AddInWish struct{}

const addInWishCommandName = "加收藏"

func (a *AddInWish) Definition() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Name:        "加收藏",
		Description: "把遊戲加到收藏(ErogameScape)",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:         discordgo.ApplicationCommandOptionString,
				Name:         "keyword",
				Description:  "關鍵字",
				Autocomplete: true,
				Required:     true,
			},
		},
	}
}

func (a *AddInWish) Handler(s *discordgo.Session, i *discordgo.InteractionCreate) {
	a.HandleComponent(s, i, nil)
}

// 加收藏Handler
func (a *AddInWish) HandleComponent(s *discordgo.Session, i *discordgo.InteractionCreate, cid *utils.CIDV2) {
	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Flags: discordgo.MessageFlagsEphemeral,
		},
	})

	if cid != nil {
		if cid.GetBehaviorID() != utils.UserDataOperationBehavior {
			utils.HandleError(kurohelpererrors.ErrCIDBehaviorMismatch, s, i)
			return
		}
		userDataCID, err := cid.ToUserDataOperationCIDV2()
		if err != nil {
			utils.HandleError(err, s, i)
			return
		}

		// get cache
		cacheValue, err := cache.UserInfoCache.Get(userDataCID.CacheID)
		if err != nil {
			utils.HandleError(err, s, i)
			return
		}
		resValue := cacheValue.(kurohelperdb.GameErogs)
		res := &resValue

		userID := utils.GetUserID(i)
		userName := utils.GetUsername(i)
		if strings.TrimSpace(userID) != "" && strings.TrimSpace(userName) != "" {
			err := usergame.AddInWish(kurohelperdb.Dbs, usergame.DiscordUser{ID: userID, Name: userName}, *res)
			if err != nil {
				utils.HandleError(err, s, i)
				return
			}

			// 確保新建立的使用者有加入快取
			if _, ok := store.UserStore[userID]; !ok {
				store.UserStore[userID] = struct{}{}
			}

			embed := &discordgo.MessageEmbed{
				Title: "加入成功！",
				Color: 0x90B44B,
			}
			utils.InteractionEmbedRespondForSelf(s, i, embed, nil, true)
			slog.Info("加收藏成功", "使用者ID", userID, "遊戲ID", res.ID, "遊戲名稱", res.Name)
		} else { // 找不到使用者，此狀況應該會是Discord官方問題或是程式碼邏輯問題
			embed := &discordgo.MessageEmbed{
				Title: "找不到使用者！",
				Color: 0x90B44B,
			}
			utils.InteractionEmbedRespondForSelf(s, i, embed, nil, true)
		}
	} else {
		keyword, err := utils.GetOptions(i, "keyword")
		if err != nil {
			utils.HandleError(err, s, i)
			return
		}

		res, err := usergame.FindGame(keyword)
		if err != nil {
			utils.HandleError(err, s, i)
			return
		}

		idStr := uuid.New().String()
		cache.UserInfoCache.Set(idStr, *res)

		messageComponent := []discordgo.MessageComponent{
			discordgo.Button{
				Label:    "✅",
				Style:    discordgo.PrimaryButton,
				CustomID: utils.MakeUserDataOperationCIDV2(addInWishCommandName, idStr, res.ID),
			},
		}
		actionsRow := utils.MakeActionsRow(messageComponent)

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
			Color: 0x90B44B,
			Fields: []*discordgo.MessageEmbedField{
				{
					Name:   "發行機種",
					Value:  category,
					Inline: false,
				},
				{
					Name:   "確認",
					Value:  "你確定要加入收藏嗎?",
					Inline: false,
				},
			},
			Image: image,
		}
		utils.InteractionEmbedRespondForSelf(s, i, embed, actionsRow, true)
	}
}
func (a *AddInWish) Autocomplete(s *discordgo.Session, i *discordgo.InteractionCreate) {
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
