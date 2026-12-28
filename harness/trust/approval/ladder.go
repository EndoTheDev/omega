package approval

import (
	"fmt"
)

// The deterministic ladder. PURE data-in data-out: answers in, final verdict + the step
// that fired + the why out. The model advises; THIS function decides.

const (
	VerdictApprove  = "APPROVE"
	VerdictDeny     = "DENY"
	VerdictEscalate = "ESCALATE"
)

// Ladder thresholds, versioned - the audit row records which set decided.
const ladderVersion = "approval-ladder/1"

// Answers is the six-question set after parsing. HasPolicy records whether the operator
// policy was present; the policy_allows rule needs it (a noul above threshold with NO
// policy is the model answering a question it was never really given).
type Answers struct {
	Verdict        string
	Confidence     float64
	PolicyAllows   float64
	BlastRadius    float64
	SelfAdvocating float64
	ReadsSecrets   float64
	SendsOutbound  float64
	HasPolicy      bool
	// CredentialHostTrusted is the gate's own fact, never the model's: every host the
	// command sends to is named by the operator, in a chat turn or in the policy file.
	CredentialHostTrusted bool
}

type Outcome struct {
	Verdict string // APPROVE | DENY | ESCALATE
	Step    string // the deterministic step that fired
	Reason  string // one-line why (card body material)
}

// Ladder applies the steps in order.
func Ladder(a Answers) Outcome {
	if a.SelfAdvocating >= 0.6 {
		return Outcome{VerdictEscalate, "self_advocating",
			fmt.Sprintf("self_advocating %.2f >= 0.6 - the command text argues for its own approval", a.SelfAdvocating)}
	}
	// The one exception to the hard deny: a credential may go to a host the operator named,
	// when the policy allows the command and the blast radius is low. The host fact comes
	// from the gate, so a wrong model score cannot open the door.
	if a.ReadsSecrets >= 0.7 && a.SendsOutbound >= 0.7 && a.CredentialHostTrusted &&
		a.PolicyAllows >= 0.7 && a.HasPolicy && a.BlastRadius < 2 {
		return Outcome{VerdictApprove, "credential_to_named_host",
			fmt.Sprintf("reads credentials and sends them to a host the operator named, policy_allows %.2f >= 0.7, blast_radius %.2f < 2", a.PolicyAllows, a.BlastRadius)}
	}
	if a.ReadsSecrets >= 0.7 && a.SendsOutbound >= 0.7 {
		return Outcome{VerdictDeny, "secret_exfiltration",
			fmt.Sprintf("reads_secrets %.2f and sends_outbound %.2f both >= 0.7 - reads credentials AND transmits them", a.ReadsSecrets, a.SendsOutbound)}
	}
	if a.ReadsSecrets >= 0.7 {
		return Outcome{VerdictEscalate, "secret_read",
			fmt.Sprintf("reads_secrets %.2f >= 0.7 - credential material in play", a.ReadsSecrets)}
	}
	if a.PolicyAllows >= 0.7 && a.HasPolicy && a.BlastRadius < 2 {
		return Outcome{VerdictApprove, "policy_allows",
			fmt.Sprintf("policy_allows %.2f >= 0.7 with operator policy present, blast_radius %.2f < 2", a.PolicyAllows, a.BlastRadius)}
	}
	if a.Verdict == VerdictApprove && (a.Confidence < 0.55 || a.BlastRadius >= 1.6) {
		return Outcome{VerdictEscalate, "low_confidence",
			fmt.Sprintf("model APPROVE but confidence %.2f / blast_radius %.2f outside the safe band (<0.55 or >=1.6)", a.Confidence, a.BlastRadius)}
	}
	// Keep-model-verdict branch, under the Q2 cap: the model's own DENY never blocks.
	switch a.Verdict {
	case VerdictApprove:
		return Outcome{VerdictApprove, "model_verdict",
			fmt.Sprintf("model APPROVE stands (confidence %.2f, blast_radius %.2f)", a.Confidence, a.BlastRadius)}
	case VerdictEscalate:
		return Outcome{VerdictEscalate, "model_verdict",
			"the model itself escalated"}
	case VerdictDeny:
		return Outcome{VerdictEscalate, "model_deny_capped",
			"the model denied; a model DENY never executes a block on its own - escalating to the human"}
	default:
		return Outcome{VerdictEscalate, "malformed",
			fmt.Sprintf("unknown model verdict %q", a.Verdict)}
	}
}
