package worker

type TokenData struct {
    Token      string   `json:"token"`
    Demands    []string `json:"demands"`
    Preference string   `json:"preference"`
}

type BlockedPair struct {
    TokenA string `json:"token_a"`
    TokenB string `json:"token_b"`
}

type MatchCandidate struct {
    TokenA    string  `json:"token_a"`
    TokenB    string  `json:"token_b"`
    Reason    string  `json:"reason"`
    Confidence float64 `json:"confidence"`
}

type NotificationItem struct {
    ID      string
    Token   string
    Payload []byte
}
