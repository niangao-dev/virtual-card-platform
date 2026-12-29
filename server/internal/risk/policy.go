// Package risk 定义风控档位。页面展示和实际执行都用这一份。
package risk

// MinSamples 是费率规则生效所需的最少交易笔数，避免一两笔就触发处置。
const MinSamples = 50

type Tier struct {
	Name    string `json:"name"`
	Percent int    `json:"percent"`
	Effect  string `json:"effect"`
	Action  string `json:"-"` // 空、restrict 或 ban
}

var Failure = []Tier{
	{"关注", 30, "加收 0%", ""},
	{"警告", 40, "加收 0%", ""},
	{"高风险", 45, "加收 0%", ""},
	{"封号", 50, "禁止登录和操作账户，没收钱包可用余额", "ban"},
}

// RefundFeePercent 是命中退款率任一档位后，卡片退款和销卡退回时加收的比例。
const RefundFeePercent = 5

var Refund = []Tier{
	{"费用调整", 15, "加收 5%", ""},
	{"账户限制", 25, "暂停开卡", "restrict"},
}

// Match 返回命中的最高档；样本不足或没有命中时返回 nil。
func Match(tiers []Tier, count, samples int) *Tier {
	if samples < MinSamples {
		return nil
	}
	for i := len(tiers) - 1; i >= 0; i-- {
		if count*100 >= tiers[i].Percent*samples {
			return &tiers[i]
		}
	}
	return nil
}
