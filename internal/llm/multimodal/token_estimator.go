package multimodal

import (
	"math"

	"codementor/internal/session"
)

const (
	// DefaultFallbackInputLimit is used ONLY when a provider API omits inputTokenLimit
	// and the user has not saved a ModelUserOverride (spec.md §13.2).
	DefaultFallbackInputLimit  = 32000
	DefaultFallbackOutputLimit = 4096
)

// EffectiveCapabilities resolves API-discovered specs merged with optional user overrides.
type EffectiveCapabilities struct {
	InputTokenLimit   int  `json:"inputTokenLimit"`
	OutputTokenLimit  int  `json:"outputTokenLimit"`
	SupportsVision    bool `json:"supportsVision"`
	SupportsPDF       bool `json:"supportsPDF"`
	SupportsAudio     bool `json:"supportsAudio"`
	SupportsVideo     bool `json:"supportsVideo"`
	SupportsTools     bool `json:"supportsTools"`
	SupportsReasoning bool `json:"supportsReasoning"`
	IsAPISpecMissing  bool `json:"isApiSpecMissing"`
}

// BudgetCheckResult mirrors spec.md §13.2 context budget calculation and attachment validation state.
type BudgetCheckResult struct {
	EstimatedPromptTokens int     `json:"estimatedPromptTokens"`
	UsableInputBudget     int     `json:"usableInputBudget"`
	EffectiveInputLimit   int     `json:"effectiveInputLimit"`
	BudgetRatio           float64 `json:"budgetRatio"`
	IsBudgetWarn          bool    `json:"isBudgetWarn"`
	IsBudgetBlocked       bool    `json:"isBudgetBlocked"`
	IsAPISpecMissing      bool    `json:"isApiSpecMissing"`
	AttachmentError       string  `json:"attachmentError,omitempty"`
}

// ResolveCapabilities merges ModelSpec with any user-saved ModelUserOverride.
func ResolveCapabilities(spec session.ModelSpec) EffectiveCapabilities {
	inLim := spec.InputTokenLimit
	outLim := spec.OutputTokenLimit
	vis := spec.SupportsVision
	pdf := spec.SupportsPDF
	aud := spec.SupportsAudio
	vid := spec.SupportsVideo
	tools := spec.SupportsTools
	reasoning := spec.SupportsReasoning

	hasUserIn := false
	if spec.Override != nil {
		if spec.Override.InputTokenLimit != nil && *spec.Override.InputTokenLimit > 0 {
			inLim = *spec.Override.InputTokenLimit
			hasUserIn = true
		}
		if spec.Override.OutputTokenLimit != nil && *spec.Override.OutputTokenLimit > 0 {
			outLim = *spec.Override.OutputTokenLimit
		}
		if spec.Override.SupportsVision != nil {
			vis = *spec.Override.SupportsVision
		}
		if spec.Override.SupportsPDF != nil {
			pdf = *spec.Override.SupportsPDF
		}
		if spec.Override.SupportsAudio != nil {
			aud = *spec.Override.SupportsAudio
		}
		if spec.Override.SupportsVideo != nil {
			vid = *spec.Override.SupportsVideo
		}
		if spec.Override.SupportsTools != nil {
			tools = *spec.Override.SupportsTools
		}
		if spec.Override.SupportsReasoning != nil {
			reasoning = *spec.Override.SupportsReasoning
		}
	}

	apiMissing := spec.InputTokenLimit <= 0 && !hasUserIn
	if inLim <= 0 {
		inLim = DefaultFallbackInputLimit
	}
	if outLim <= 0 {
		outLim = DefaultFallbackOutputLimit
	}

	return EffectiveCapabilities{
		InputTokenLimit:   inLim,
		OutputTokenLimit:  outLim,
		SupportsVision:    vis,
		SupportsPDF:       pdf,
		SupportsAudio:     aud,
		SupportsVideo:     vid,
		SupportsTools:     tools,
		SupportsReasoning: reasoning,
		IsAPISpecMissing:  apiMissing,
	}
}

// EvaluateBudget calculates usable input budget and warning/blocking flags per spec.md §13.2.
func EvaluateBudget(spec session.ModelSpec, estimatedPromptTokens int) BudgetCheckResult {
	caps := ResolveCapabilities(spec)

	reservedOut := caps.OutputTokenLimit
	if reservedOut > 8192 {
		reservedOut = 8192
	}
	usable := int(math.Floor(float64(caps.InputTokenLimit)*0.80)) - reservedOut
	if usable < 2048 {
		usable = 2048
	}

	if estimatedPromptTokens < 0 {
		estimatedPromptTokens = 0
	}
	ratio := float64(estimatedPromptTokens) / float64(usable)

	return BudgetCheckResult{
		EstimatedPromptTokens: estimatedPromptTokens,
		UsableInputBudget:     usable,
		EffectiveInputLimit:   caps.InputTokenLimit,
		BudgetRatio:           ratio,
		IsBudgetWarn:          ratio >= 0.75,
		IsBudgetBlocked:       ratio > 0.95,
		IsAPISpecMissing:      caps.IsAPISpecMissing,
	}
}
