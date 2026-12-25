package user

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"

	"kurohelper"
	"kurohelper/internal/cache"
	"kurohelper/internal/commands"
	"kurohelper/internal/discord"
	"kurohelper/internal/executor"

	"kurohelperservice"
	kurohelperdb "kurohelperservice/db"
	"kurohelperservice/provider/erogs"
)

type UserInfo struct {
	User              kurohelperdb.User
	UserGames         []kurohelperdb.UserGame
	CompletedCount    int
	WishCount         int
	BrandStatistics   []kurohelperdb.BrandCount
	VoiceActorRanking string
	Avatar            string
}

type GetUserinfo struct{}

const (
	userInfoCommandName  = "個人資料"
	userInfoItemsPerPage = 5
)

func (g *GetUserinfo) Definition() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Name:        userInfoCommandName,
		Description: "取得個人資料",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionUser,
				Name:        "user",
				Description: "要查詢的使用者（選填）",
				Required:    false,
			},
		},
	}
}

func (g *GetUserinfo) Handler(s *discordgo.Session, i *discordgo.InteractionCreate) {
	g.HandleComponent(s, i, nil)
}

func (g *GetUserinfo) HandleComponent(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) {
	responseType := discordgo.InteractionResponseDeferredChannelMessageWithSource
	if cid != nil {
		responseType = discordgo.InteractionResponseDeferredMessageUpdate
	}
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: responseType}); err != nil {
		slog.Error("個人資料延遲回應失敗", "guildID", i.GuildID, "responseType", responseType)
		return
	}

	page, actionsRow, err := resolveUserInfoPage(s, i, cid)
	if err != nil {
		executor.HandleErrorV2(err, s, i, discord.WebhookEditRespond)
		return
	}
	discord.WebhookEditRespond(s, i, buildUserInfoComponents(page, actionsRow))
}

func resolveUserInfoPage(s *discordgo.Session, i *discordgo.InteractionCreate, cid *discord.CIDV2) (userInfoPage, *discordgo.ActionsRow, error) {
	if cid == nil {
		info, err := loadUserInfo(s, i)
		if err != nil {
			return userInfoPage{}, nil, err
		}
		var cacheID string
		if len(info.UserGames) > userInfoItemsPerPage {
			cacheID = uuid.NewString()
			cache.UserInfoCache.Set(cacheID, info)
		}
		return paginateUserInfo(info, 1, cacheID)
	}

	if cid.GetBehaviorID() != discord.PageBehavior {
		return userInfoPage{}, nil, kurohelper.ErrCIDBehaviorMismatch
	}
	pageCID, err := cid.ToPageCIDV2()
	if err != nil {
		return userInfoPage{}, nil, kurohelper.ErrCIDBehaviorMismatch
	}
	info, err := cachedUserInfo(pageCID.CacheID)
	if err != nil {
		return userInfoPage{}, nil, err
	}
	return paginateUserInfo(info, pageCID.Value, pageCID.CacheID)
}

// userInfoPage 是首頁與翻頁共用的顯示內容，頁碼和按鈕由呼叫端處理。
type userInfoPage struct {
	title, createdAt, avatar    string
	titles, brands, voiceActors string
	gameHeader                  string
	games                       []userInfoGame
}

type userInfoGame struct {
	text, coverURL string
}

func paginateUserInfo(info UserInfo, currentPage int, cacheID string) (userInfoPage, *discordgo.ActionsRow, error) {
	total := len(info.UserGames)
	totalPages := max(1, (total+userInfoItemsPerPage-1)/userInfoItemsPerPage)
	if currentPage < 1 {
		currentPage = 1
	}
	if currentPage > totalPages {
		currentPage = totalPages
	}

	start := (currentPage - 1) * userInfoItemsPerPage
	end := min(start+userInfoItemsPerPage, total)
	page := buildUserInfoPage(info, info.UserGames[start:end], start+1)
	if totalPages == 1 {
		return page, nil, nil
	}

	row, err := discord.MakeChangePageComponent(userInfoCommandName, "", currentPage, totalPages, cacheID)
	return page, row, err
}

func buildUserInfoPage(info UserInfo, games []kurohelperdb.UserGame, startNo int) userInfoPage {
	items := make([]userInfoGame, 0, len(games))
	for idx := range games {
		items = append(items, userInfoGame{
			text:     formatUserGameLine(startNo+idx, &games[idx]),
			coverURL: userGameCoverURL(games[idx].GameErogs),
		})
	}

	return userInfoPage{
		title:       info.User.Name + " 的個人資料",
		createdAt:   info.User.CreatedAt.Local().Format("2006-01-02"),
		avatar:      info.Avatar,
		titles:      formatUserTitles(info.User.Titles),
		brands:      formatUserBrands(info.BrandStatistics),
		voiceActors: info.VoiceActorRanking,
		gameHeader:  fmt.Sprintf("遊戲列表（✅ 已玩 %d / ❤️ 收藏 %d）", info.CompletedCount, info.WishCount),
		games:       items,
	}
}

func buildUserInfoComponents(page userInfoPage, actionsRow *discordgo.ActionsRow) []discordgo.MessageComponent {
	color := 0xB481BB
	divider := true
	content := []discordgo.MessageComponent{
		discordgo.Section{
			Components: []discordgo.MessageComponent{
				discordgo.TextDisplay{Content: "## " + page.title + "\n資料建檔日期：" + page.createdAt},
			},
			Accessory: &discordgo.Thumbnail{Media: discordgo.UnfurledMediaItem{URL: page.avatar}},
		},
		discordgo.Separator{Divider: &divider},
		discordgo.TextDisplay{Content: "### 稱號\n" + page.titles},
		discordgo.TextDisplay{Content: "### 玩過最多（公司品牌）\n" + page.brands},
		discordgo.TextDisplay{Content: "### 接觸最多聲優\n" + page.voiceActors},
		discordgo.Separator{Divider: &divider},
		discordgo.TextDisplay{Content: "### " + page.gameHeader},
		discordgo.TextDisplay{Content: commands.GameFlagsLegend},
	}
	if len(page.games) == 0 {
		content = append(content, discordgo.TextDisplay{Content: "**無資料**"})
	}
	for _, game := range page.games {
		content = append(content, discordgo.Section{
			Components: []discordgo.MessageComponent{discordgo.TextDisplay{Content: game.text}},
			Accessory:  &discordgo.Thumbnail{Media: discordgo.UnfurledMediaItem{URL: game.coverURL}},
		})
	}
	if actionsRow != nil {
		content = append(content, actionsRow)
	}
	return []discordgo.MessageComponent{
		discordgo.Container{AccentColor: &color, Components: content},
	}
}

func formatUserBrands(brandStatistics []kurohelperdb.BrandCount) string {
	// 依遊玩數量分星級（相同數量的公司合併在同一行），最多顯示 5 個星級
	listData := make([]string, 0, 5)
	tier := 0
	for i := 0; i < len(brandStatistics); {
		count := brandStatistics[i].Count
		names := make([]string, 0)
		// brandStatistics 已依 count 由大到小排序，相同數量必相鄰
		for i < len(brandStatistics) && brandStatistics[i].Count == count {
			names = append(names, brandStatistics[i].BrandName)
			i++
		}
		star := strings.Repeat("⭐", 5-tier)
		listData = append(listData, fmt.Sprintf("%s **%s: (%d)**", star, strings.Join(names, " | "), count))
		tier++
		if tier >= 5 {
			break
		}
	}

	if len(listData) == 0 {
		listData = append(listData, "**無資料**")
	}
	return strings.Join(listData, "\n")
}

func loadUserInfo(s *discordgo.Session, i *discordgo.InteractionCreate) (UserInfo, error) {
	requesterID := discord.GetUserID(i)
	targetID, ok := selectedUserDiscordID(i)
	if !ok {
		targetID = requesterID
	}

	user, err := kurohelperdb.GetUserByDiscordID(kurohelperdb.Dbs, targetID)
	if err != nil {
		return UserInfo{}, err
	}
	if targetID != requesterID && user.PrivateGameData {
		return UserInfo{}, kurohelper.ErrPrivateGameData
	}

	games, err := kurohelperdb.GetUserGameByDiscordID(kurohelperdb.Dbs, targetID)
	if err != nil {
		return UserInfo{}, err
	}
	brands, err := kurohelperdb.GetUserHasPlayedBrandCount(targetID)
	if err != nil {
		return UserInfo{}, err
	}
	user.Titles, err = kurohelperdb.GetTitlesByUserID(kurohelperdb.Dbs, user.ID)
	if err != nil {
		return UserInfo{}, err
	}

	avatar := discordgo.EndpointDefaultUserAvatar(0)
	if discordUser, err := s.User(targetID); err == nil {
		avatar = discord.GetAvatarURL(discordUser)
	}

	displayGames, completed, wishes := summarizeUserGames(games)
	return UserInfo{
		User:              user,
		UserGames:         displayGames,
		CompletedCount:    completed,
		WishCount:         wishes,
		BrandStatistics:   brands,
		VoiceActorRanking: loadVoiceActorRanking(displayGames),
		Avatar:            avatar,
	}, nil
}

func summarizeUserGames(games []kurohelperdb.UserGame) ([]kurohelperdb.UserGame, int, int) {
	filtered := make([]kurohelperdb.UserGame, 0, len(games))
	var completed, wishes int
	for _, game := range games {
		if game.Status == kurohelperdb.UserGameStatusNone && !game.BlackListMark && !game.WishListMark {
			continue
		}
		filtered = append(filtered, game)
		if game.Status == kurohelperdb.UserGameStatusFinished {
			completed++
		}
		if game.WishListMark {
			wishes++
		}
	}
	return filtered, completed, wishes
}

func selectedUserDiscordID(i *discordgo.InteractionCreate) (string, bool) {
	for _, opt := range i.ApplicationCommandData().Options {
		if opt.Name != "user" {
			continue
		}
		id, ok := opt.Value.(string)
		if !ok {
			return "", false
		}
		id = strings.TrimSpace(id)
		if id == "" {
			return "", false
		}
		return id, true
	}
	return "", false
}

func cachedUserInfo(cacheID string) (UserInfo, error) {
	value, err := cache.UserInfoCache.Get(cacheID)
	if err != nil {
		return UserInfo{}, err
	}
	info, ok := value.(UserInfo)
	if !ok {
		return UserInfo{}, kurohelperservice.ErrCacheLost
	}
	return info, nil
}

func loadVoiceActorRanking(userGames []kurohelperdb.UserGame) string {
	const noData = "**無資料**"
	var gameIDs []int
	for _, game := range userGames {
		if game.Status == kurohelperdb.UserGameStatusFinished {
			gameIDs = append(gameIDs, game.GameErogsID)
		}
	}
	if len(gameIDs) == 0 {
		return noData
	}

	creators, err := erogs.SearchCreatorListByGameIDs(gameIDs)
	if err != nil {
		if errors.Is(err, kurohelperservice.ErrSearchNoContent) {
			return noData
		}
		slog.Warn("查詢已玩遊戲聲優失敗", "err", err)
		return "暫時無法取得聲優資料"
	}

	const voiceActorShubetu = 5
	type voiceActor struct {
		id        int
		name      string
		gameCount int
	}
	var actors []voiceActor
	for _, creator := range creators {
		for _, role := range creator.Roles {
			if role.Shubetu == voiceActorShubetu && role.GameCount > 0 {
				actors = append(actors, voiceActor{creator.ID, creator.Name, role.GameCount})
				break
			}
		}
	}
	if len(actors) == 0 {
		return noData
	}

	sort.Slice(actors, func(i, j int) bool {
		if actors[i].gameCount == actors[j].gameCount {
			return actors[i].id < actors[j].id
		}
		return actors[i].gameCount > actors[j].gameCount
	})

	actors = actors[:min(5, len(actors))]
	lines := make([]string, 0, len(actors))
	for i, rank := 0, 1; i < len(actors); rank++ {
		count := actors[i].gameCount
		var names []string
		for i < len(actors) && actors[i].gameCount == count {
			actor := actors[i]
			names = append(names, "**"+kurohelper.TruncateRunes(actor.name, 80)+"**")
			i++
		}
		lines = append(lines, fmt.Sprintf("🏆%d. %s（%d 款）", rank, strings.Join(names, " | "), count))
	}
	return strings.Join(lines, "\n")
}

func formatUserTitles(titles []kurohelperdb.Title) string {
	if len(titles) == 0 {
		return "**無稱號**"
	}

	lines := make([]string, 0, len(titles))
	for _, title := range titles {
		name := strings.TrimSpace(title.Name)
		if symbol := strings.TrimSpace(title.Symbol); symbol != "" {
			name = fmt.Sprintf(":%s: %s", symbol, name)
		}
		line := "**" + name + "**"
		if description := strings.TrimSpace(title.Description); description != "" {
			line += " — " + description
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func userGameCoverURL(game *kurohelperdb.GameErogs) string {
	if game != nil {
		for _, url := range []string{game.Image, game.GameImageURL} {
			if kurohelperservice.IsValidURL(url) {
				return strings.TrimSpace(url)
			}
		}
	}
	return commands.PlaceholderImageURL
}

func formatUserGameLine(index int, ug *kurohelperdb.UserGame) string {
	title := "未知遊戲"
	if game := ug.GameErogs; game != nil {
		if name := strings.TrimSpace(game.Name); name != "" {
			title = name
		}
		if game.BrandErogs != nil {
			if brand := strings.TrimSpace(game.BrandErogs.Name); brand != "" {
				title += " | " + brand
			}
		}
	}

	lines := []string{fmt.Sprintf("**%d. %s**", index, title)}
	if flags := commands.FormatGameFlags(ug.Status, ug.WishListMark); flags != "" {
		lines = append(lines, flags)
	}
	finishedDate := "無"
	if ug.FinishedDate != nil && !ug.FinishedDate.IsZero() {
		finishedDate = ug.FinishedDate.Local().Format("2006-01-02")
	}
	lines = append(lines, "完成日期："+finishedDate)
	return strings.Join(lines, "\n")
}
