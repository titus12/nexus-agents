package knowledgemap

import "testing"

func TestSearchMatchesTwoCharacterCJKWords(t *testing.T) {
	domains := []Domain{{ID: "push", Entries: []Entry{
		{ID: "push-delivery", Title: "推送投递", Queries: []string{"推送为什么没收到"}},
		{ID: "login", Title: "Login flow", Queries: []string{"how login works"}},
	}}}
	hits := Search(domains, "推送 丢失", 5)
	if len(hits) != 1 || hits[0].Entry.ID != "push-delivery" {
		t.Fatalf("hits = %#v, want push-delivery", hits)
	}
}

// A term that only the target purpose mentions (the map's own wording for what the file does) must
// still find the entry, but rank below an entry whose title is about it.
func TestSearchUsesTargetPurpose(t *testing.T) {
	domains := []Domain{
		{ID: "a-content", Entries: []Entry{{ID: "types", Title: "Content types", Status: StatusFresh,
			Targets: []Target{{Path: "Assets/Types.cs", Symbol: "ChatTranslateType", Purpose: "确认翻译和敏感词处理类型"}}}}},
		{ID: "z-profanity", Entries: []Entry{{ID: "profanity", Title: "敏感词过滤", Status: StatusFresh}}},
	}
	hits := Search(domains, "敏感词", 5)
	if len(hits) != 2 || hits[0].Entry.ID != "profanity" || hits[1].Entry.ID != "types" {
		t.Fatalf("hits = %#v, want title match then purpose match", hits)
	}
}

func TestSearchRanksByFieldWeight(t *testing.T) {
	// Domain "a-content" sorts first, so any ID tie-break ahead of field weight would put it on top.
	passing := Domain{ID: "a-content", Entries: []Entry{{ID: "moderation", Title: "Content moderation", Status: StatusFresh,
		SearchText: []string{"also sets the target language of 推送 messages"}}}}
	cases := []struct {
		name    string
		domains []Domain
		query   string
		want    string
	}{
		{name: "title outranks a passing searchText mention", query: "推送", want: "push-events", domains: []Domain{passing,
			{ID: "z-push", Entries: []Entry{{ID: "push-events", Title: "推送消息与会话事件", Status: StatusFresh}}}}},
		{name: "target symbol is searchable", query: "RtcSessionManager", want: "session", domains: []Domain{passing,
			{ID: "z-session", Entries: []Entry{{ID: "session", Title: "Lifecycle entry", Status: StatusFresh,
				Targets: []Target{{Path: "Assets/Session.cs", Symbol: "RtcSessionManager.Start"}}}}}}},
		{name: "target file name is searchable", query: "QaApiInventoryGenerator.cs", want: "inventory", domains: []Domain{passing,
			{ID: "z-inventory", Entries: []Entry{{ID: "inventory", Title: "Build the catalog", Status: StatusFresh,
				Targets: []Target{{Path: "Assets/Api/QaApiInventoryGenerator.cs"}}}}}}},
		{name: "fresh outranks stale at equal weight", query: "推送", want: "fresh", domains: []Domain{
			{ID: "a-stale", Entries: []Entry{{ID: "stale", Title: "推送旧条目", Status: StatusStale}}},
			{ID: "z-fresh", Entries: []Entry{{ID: "fresh", Title: "推送新条目", Status: StatusFresh}}}}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			hits := Search(testCase.domains, testCase.query, 5)
			if len(hits) == 0 || hits[0].Entry.ID != testCase.want {
				t.Fatalf("hits = %#v, want %s first", hits, testCase.want)
			}
		})
	}
}
