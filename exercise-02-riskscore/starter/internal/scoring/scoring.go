// Package scoring computes a security score for a money operation by comparing
// it with the user's usual behaviour (README §3).
//
// STARTER FILE: the exported names, types and struct tags below are the
// contract. riskcheck and the HTTP/MongoDB checks depend on them, so don't
// rename or remove anything. Your job is to implement Score (and add any
// unexported helpers you like).
//
// Keep this package pure: no MongoDB, no HTTP, no logging, no goroutines.
package scoring

// Operation is the kind of money movement being scored.
type Operation string

const (
	Withdraw Operation = "withdraw"
	Ingress  Operation = "ingress"
)

// Risk is the bucket a score falls into.
type Risk string

const (
	Low    Risk = "low"
	Medium Risk = "medium"
	High   Risk = "high"
)

// Profile is a user's usual behaviour (mirrors a user_profiles document).
//
// The bson tags are the MongoDB field names. A typo here still compiles, but
// the field silently decodes as its zero value.
type Profile struct {
	UserID                  string   `bson:"user_id"`
	CommonIPs               []string `bson:"common_ips"`
	AverageWithdrawalAmount float64  `bson:"average_money_withdrawal_amount"`
	AverageIngressAmount    float64  `bson:"average_money_ingress_amount"`
	WithdrawalCount         int64    `bson:"withdrawal_count"`
	IngressCount            int64    `bson:"ingress_count"`
}

// Input is everything the scorer needs. The caller gathers it.
type Input struct {
	Operation      Operation
	Amount         float64
	IP             string
	Profile        *Profile // nil = user has no profile yet
	RecentRequests int64    // this user's requests in the last 60 s (excluding this one)
}

// Result is the verdict for one request.
type Result struct {
	Score   int      // 0..100, 100 = looks completely normal
	Risk    Risk     // derived from Score
	Reasons []string // empty (not nil) when nothing was suspicious, in rule order
}

// Score applies the rules in README §3 and returns the verdict.
func Score(in Input) Result {
	panic("TODO: implement the rules in README §3")
}
