package vndb

import (
	"fmt"

	"github.com/bwmarrin/discordgo"

	"kurohelper/internal/discord"
	"kurohelper/internal/executor"
	"kurohelperservice/provider/vndb"
)

type VNDBStats struct{}

func (v *VNDBStats) Definition() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Name:        "vndb統計資料",
		Description: "取得VNDB統計資料",
	}
}

func (v *VNDBStats) Handler(s *discordgo.Session, i *discordgo.InteractionCreate) {
	r, err := vndb.GetStats()
	if err != nil {
		executor.HandleError(err, s, i)
		return
	}

	embed := &discordgo.MessageEmbed{
		Title: "VNDB統計資料",
		Color: 0x04108e,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "角色收錄數量",
				Value:  fmt.Sprintf("%d筆", r.Chars),
				Inline: true,
			},
			{
				Name:   "公司/品牌收錄數量",
				Value:  fmt.Sprintf("%d筆", r.Producers),
				Inline: true,
			},
			{
				Name:   "發行版本收錄數量",
				Value:  fmt.Sprintf("%d筆", r.Releases),
				Inline: true,
			},
			{
				Name:   "標籤收錄數量",
				Value:  fmt.Sprintf("%d筆", r.Tags),
				Inline: true,
			},
			{
				Name:   "角色特徵收錄數量",
				Value:  fmt.Sprintf("%d筆", r.Traits),
				Inline: true,
			},
			{
				Name:   "視覺小說收錄數量",
				Value:  fmt.Sprintf("%d筆", r.VN),
				Inline: true,
			},
		},
	}
	discord.InteractionEmbedRespond(s, i, embed, nil, false)
}
