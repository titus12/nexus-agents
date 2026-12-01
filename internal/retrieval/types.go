package retrieval

const DefaultRetrieveMaxTokens = 6000

type MatchedAlias struct {
	Alias       string `json:"alias,omitempty"`
	PairedAlias string `json:"pairedAlias,omitempty"`
	Domain      string `json:"domain,omitempty"`
	Source      string `json:"source,omitempty"`
}

type RetrievalResult struct {
	Query                   string                 `json:"query"`
	Mode                    string                 `json:"mode"`
	Engine                  string                 `json:"engine,omitempty"`
	Scope                   string                 `json:"scope,omitempty"`
	ProjectIDs              []string               `json:"projectIds,omitempty"`
	NormalizedQuery         string                 `json:"normalizedQuery,omitempty"`
	Sources                 []KnowledgeSource      `json:"sources,omitempty"`
	Degraded                bool                   `json:"degraded,omitempty"`
	FallbackReason          string                 `json:"fallbackReason,omitempty"`
	MatchedDomain           string                 `json:"matchedDomain,omitempty"`
	MatchedAlias            MatchedAlias           `json:"matchedAlias,omitempty"`
	Confidence              float64                `json:"confidence"`
	Terms                   []string               `json:"terms"`
	Required                []KnowledgeContextItem `json:"required"`
	Optional                []KnowledgeContextItem `json:"optional"`
	Related                 []KnowledgeContextItem `json:"related"`
	MissingFiles            []string               `json:"missingFiles"`
	Omitted                 []KnowledgeOmittedItem `json:"omitted"`
	RoutingDocuments        []string               `json:"routingDocuments"`
	LoadedKnowledgeMarkdown string                 `json:"loadedKnowledgeMarkdown"`
	QueryRewrite            QueryRewriteResult     `json:"queryRewrite,omitempty"`
	TokenBudget             TokenBudget            `json:"tokenBudget"`
	Diagnostics             RetrievalDiagnostics   `json:"diagnostics"`
	Reason                  string                 `json:"reason"`
}

type RetrievalDiagnostics struct {
	Searched    []DiagnosedProject   `json:"searched"`
	NotSearched []NotSearchedProject `json:"notSearched"`
	Degraded    bool                 `json:"degraded"`
	ZeroHit     bool                 `json:"zeroHit"`
	Complete    bool                 `json:"complete"`
}

type DiagnosedProject struct {
	ProjectID     string             `json:"projectId"`
	Reason        string             `json:"reason"`
	RawIndex      RawIndexDiagnostic `json:"rawIndex"`
	KnowledgeBase KnowledgeBaseState `json:"knowledgeBase"`
	Hits          RetrievalHitCounts `json:"hits"`
}

type NotSearchedProject struct {
	ProjectID string `json:"projectId"`
	Reason    string `json:"reason"`
}

type RawIndexDiagnostic struct {
	State       string `json:"state"`
	RefreshedAt string `json:"refreshedAt,omitempty"`
	Reason      string `json:"reason,omitempty"`
	// Truncated reports that the raw index stopped at its file cap, so a miss does not prove absence.
	Truncated bool `json:"truncated,omitempty"`
}

type KnowledgeBaseState struct {
	Engine   string `json:"engine"`
	Degraded bool   `json:"degraded"`
	Reason   string `json:"reason,omitempty"`
}

type RetrievalHitCounts struct {
	Raw       int `json:"raw"`
	Knowledge int `json:"knowledge"`
}

type KnowledgeSource struct {
	ProjectID string  `json:"projectId"`
	SourceID  string  `json:"sourceId"`
	Path      string  `json:"path"`
	Title     string  `json:"title,omitempty"`
	Revision  string  `json:"revision,omitempty"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet,omitempty"`
}

type ContextPackDocument struct {
	KnowledgeSource
	Content string `json:"-"`
}

type QueryRewriteResult struct {
	OriginalQuery string   `json:"originalQuery,omitempty"`
	EnglishQuery  string   `json:"englishQuery,omitempty"`
	Keywords      []string `json:"keywords,omitempty"`
	Model         string   `json:"model,omitempty"`
	Used          bool     `json:"used"`
	Triggered     bool     `json:"triggered,omitempty"`
	Error         string   `json:"error,omitempty"`
}

type KnowledgeContextItem struct {
	ProjectID string   `json:"projectId,omitempty"`
	SourceID  string   `json:"sourceId,omitempty"`
	Revision  string   `json:"revision,omitempty"`
	Path      string   `json:"path"`
	Title     string   `json:"title"`
	Type      string   `json:"type,omitempty"`
	Domain    string   `json:"domain,omitempty"`
	Heading   string   `json:"heading,omitempty"`
	StartLine int      `json:"startLine,omitempty"`
	EndLine   int      `json:"endLine,omitempty"`
	Score     float64  `json:"score"`
	Tokens    int      `json:"tokens"`
	Required  bool     `json:"required"`
	Reasons   []string `json:"reasons"`
	Snippet   string   `json:"snippet,omitempty"`
}

type TokenBudget struct {
	MaxTokens  int `json:"maxTokens"`
	UsedTokens int `json:"usedTokens"`
}

type KnowledgeOmittedItem struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}
