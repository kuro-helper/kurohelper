package executor

import (
	"errors"
	"kurohelperservice"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"

	"kurohelper"
	"kurohelper/internal/discord"
	kurohelperdb "kurohelperservice/db"
)

// 錯誤統一處理方法
func HandleError(err error, s *discordgo.Session, i *discordgo.InteractionCreate) {
	slog.Error(err.Error(), "guildID", i.GuildID)
	switch {
	case errors.Is(err, kurohelperdb.ErrUniqueViolation):
		discord.InteractionEmbedRespond(s, i, discord.MakeErrorEmbedMsg("資料已存在，此次操作無效"), nil, true)
	case errors.Is(err, gorm.ErrRecordNotFound):
		discord.InteractionEmbedRespond(s, i, discord.MakeErrorEmbedMsg("找不到資料或使用者尚未建檔"), nil, true)
	case errors.Is(err, kurohelperservice.ErrRateLimit):
		discord.InteractionEmbedRespond(s, i, discord.MakeErrorEmbedMsg("速率限制，請過約1分鐘後再試"), nil, true)
	case errors.Is(err, kurohelperservice.ErrSearchNoContent):
		discord.InteractionEmbedRespond(s, i, discord.MakeErrorEmbedMsg("找不到任何結果喔"), nil, true)
	case errors.Is(err, kurohelper.ErrTimeWrongFormat):
		discord.InteractionEmbedRespond(s, i, discord.MakeErrorEmbedMsg("日期格式錯誤，格式為YYYYMMDD"), nil, true)
	case errors.Is(err, kurohelperservice.ErrDateExceedsTomorrow):
		discord.InteractionEmbedRespond(s, i, discord.MakeErrorEmbedMsg("日期格式錯誤，完成日期不得超過今日加一天"), nil, true)
	case errors.Is(err, kurohelper.ErrPrivateGameData):
		discord.InteractionEmbedRespond(s, i, discord.MakeErrorEmbedMsg("該使用者已開啟隱私遊戲資料，無法查看"), nil, true)
	case errors.Is(err, kurohelperservice.ErrBangumiCharacterListSearchNotSupported):
		discord.InteractionEmbedRespond(s, i, discord.MakeErrorEmbedMsg("目前不支援對Bangumi使用角色列表搜尋"), nil, true)
	case errors.Is(err, kurohelperservice.ErrCacheLost):
		discord.EditEmbedRespond(s, i, discord.MakeErrorEmbedMsg("快取過期，請重新查詢"), nil)
	case errors.Is(err, kurohelperservice.ErrStatusCodeAbnormal):
		fallthrough
	case errors.Is(err, kurohelper.ErrOptionTranslateFail):
		fallthrough
	case errors.Is(err, kurohelper.ErrOptionNotFound):
		fallthrough
	default:
		discord.InteractionEmbedRespond(s, i, discord.MakeErrorEmbedMsg("該功能目前異常，請稍後再嘗試"), nil, true)
	}
}

// 錯誤統一處理方法(新版V2 API)
//
// 符合簽名的有三種函式
//
// - InteractionRespondV2
// - InteractionRespondEditComplex
// - WebhookEditRespond
func HandleErrorV2(
	err error,
	s *discordgo.Session,
	i *discordgo.InteractionCreate,
	responder func(*discordgo.Session, *discordgo.InteractionCreate, []discordgo.MessageComponent)) {
	slog.Error(err.Error(), "guildID", i.GuildID)

	errMsg := "該功能目前異常，請稍後再嘗試"
	switch {
	case errors.Is(err, kurohelperdb.ErrUniqueViolation):
		errMsg = "資料已存在，此次操作無效"
	case errors.Is(err, gorm.ErrRecordNotFound):
		errMsg = "找不到資料或使用者尚未建檔"
	case errors.Is(err, kurohelperservice.ErrRateLimit):
		errMsg = "速率限制，請過約1分鐘後再試"
	case errors.Is(err, kurohelperservice.ErrSearchNoContent):
		errMsg = "找不到任何結果喔"
	case errors.Is(err, kurohelper.ErrTimeWrongFormat):
		errMsg = "日期格式錯誤，格式為YYYYMMDD"
	case errors.Is(err, kurohelperservice.ErrDateExceedsTomorrow):
		errMsg = "日期格式錯誤，完成日期不得超過今日加一天"
	case errors.Is(err, kurohelper.ErrPrivateGameData):
		errMsg = "該使用者已開啟隱私遊戲資料，無法查看"
	case errors.Is(err, kurohelperservice.ErrBangumiCharacterListSearchNotSupported):
		errMsg = "目前不支援對Bangumi使用角色列表搜尋"
	case errors.Is(err, kurohelperservice.ErrCacheLost):
		errMsg = "快取過期，請重新查詢"
	case errors.Is(err, kurohelper.ErrCIDBehaviorMismatch):
		errMsg = "無效的操作，請重新查詢"
	default:
		errMsg = "該功能目前異常，請稍後再嘗試"
	}

	responder(s, i, discord.MakeErrorComponentV2(errMsg))
}
