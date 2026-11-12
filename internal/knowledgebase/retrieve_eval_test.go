package knowledgebase

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The evaluation corpus is a snapshot of real OpenWiki output for a Unity SDK
// (testdata/eval/entrix). Cases are developer questions written in Chinese,
// English, and as bare symbols; each names the Domain that should answer it and,
// optionally, a phrase the returned snippets must contain.
type retrievalEvalCase struct {
	Query    string
	Domain   string
	Contains string
}

var retrievalEvalCases = []retrievalEvalCase{
	{"登录授权失败后账号状态会不会被覆盖", "account-authentication", ""},
	{"ResetAuthContext 做了什么", "account-authentication", "ResetAuthContext"},
	{"reset auth context", "account-authentication", "ResetAuthContext"},
	{"AccountId 和 FPID 的区别", "account-authentication", "FPID"},
	{"怎么切换第三方登录渠道", "account-authentication", "AuthChannel"},
	{"实验分组埋点什么时候上报", "account-authentication", "pmt_ab_client_receive_variant"},
	{"兑换码校验失败怎么处理", "cdkey-redemption", ""},
	{"cdkey redeem", "cdkey-redemption", ""},
	{"LoadCdkeyGift 的作用", "cdkey-redemption", "LoadCdkeyGift"},
	{"礼包补拉", "cdkey-redemption", ""},
	{"排行榜上报分数", "player-rankings", ""},
	{"ranking send UserId 为 0", "player-rankings", ""},
	{"RankingService 请求流程", "player-rankings", "RankingService"},
	{"创建支付订单", "iap-payments", "CreateOrder"},
	{"查询库存", "iap-payments", ""},
	{"QueryOrderStatus", "iap-payments", "QueryOrderStatus"},
	{"订单发货状态怎么观察", "iap-payments", ""},
	{"通用数据本地缓存怎么存", "general-data-storage", ""},
	{"GetLocal SaveCompareVersionRaw", "general-data-storage", "SaveCompareVersionRaw"},
	{"存档压缩的字节兼容", "general-data-storage", ""},
	{"图片审核上传", "photo-moderation-and-delivery", ""},
	{"photo pass upload", "photo-moderation-and-delivery", ""},
	{"PhotoCheck 请求追踪", "photo-moderation-and-delivery", "PhotoCheck"},
	{"图片缓存什么时候清理", "photo-moderation-and-delivery", ""},
}

type retrievalEvalScore struct {
	Top1, Hit5, Content, Total int
}

func runRetrievalEval(t *testing.T, verbose bool) retrievalEvalScore {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("testdata", "eval", "entrix"))
	if err != nil {
		t.Fatal(err)
	}
	enabled := os.Getenv("KB_EVAL_REWRITE") == "1"
	options := RetrieveOptions{Mode: RetrieveModeRouting, QueryRewrite: QueryRewriteOptions{Enabled: &enabled}}
	var score retrievalEvalScore
	for _, c := range retrievalEvalCases {
		result, err := Retrieve(root, c.Query, options)
		if err != nil {
			t.Fatalf("%q: %v", c.Query, err)
		}
		score.Total++
		items := result.Required
		if len(items) > 5 {
			items = items[:5]
		}
		top1, hit5, content := false, false, c.Contains == ""
		var text strings.Builder
		for i, item := range items {
			if item.Domain == c.Domain {
				hit5 = true
				if i == 0 {
					top1 = true
				}
			}
			text.WriteString(item.Heading + "\n" + stripHTMLTags(item.Snippet) + "\n")
		}
		if c.Contains != "" && strings.Contains(strings.ToLower(text.String()), strings.ToLower(c.Contains)) {
			content = true
		}
		if top1 {
			score.Top1++
		}
		if hit5 {
			score.Hit5++
		}
		if content {
			score.Content++
		}
		if verbose {
			first := ""
			if len(items) > 0 {
				first = items[0].Domain + " | " + items[0].Heading
			}
			fmt.Printf("%-4t %-4t %-4t %-34q want=%-30s matched=%-30s conf=%.2f first=%s\n", top1, hit5, content, c.Query, c.Domain, result.MatchedDomain, result.Confidence, first)
		}
	}
	fmt.Printf("EVAL top1=%d/%d hit@5=%d/%d content=%d/%d\n", score.Top1, score.Total, score.Hit5, score.Total, score.Content, score.Total)
	return score
}

func TestRetrievalEvalReport(t *testing.T) {
	if os.Getenv("KB_EVAL_REPORT") != "1" {
		t.Skip("set KB_EVAL_REPORT=1 to print the per-query retrieval evaluation")
	}
	runRetrievalEval(t, true)
}

// The thresholds are the measured result of the lexical retrieval layer with
// the LLM rewrite disabled. Before CJK/identifier tokenization, metadata
// indexing, and Domain scoring the same corpus scored top1=10 hit@5=11.
// Remaining misses are Chinese questions against English-only prose, which the
// rewrite or short Chinese aliases cover.
func TestRetrievalEvalRegression(t *testing.T) {
	score := runRetrievalEval(t, false)
	if score.Top1 < 21 || score.Hit5 < 22 {
		t.Fatalf("retrieval quality regressed: top1=%d/%d hit@5=%d/%d", score.Top1, score.Total, score.Hit5, score.Total)
	}
}
