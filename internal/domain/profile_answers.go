package domain

import (
	"slices"
	"strconv"
	"time"
)

// Profile taste questions ("Help us get to know you"). Each question is a rule that says which answers it accepts, so a
// fourth question is one more entry in profileQuestions and nothing else changes.
const (
	QuestionConsider  = "consider_next_drink"
	QuestionFrequency = "consumption_frequency"
	QuestionFeeling   = "feeling"
)

// answerRule decides whether a stored answer value is one this question accepts.
type answerRule interface{ Accepts(value string) bool }

// choiceRule accepts one of a fixed list of values.
type choiceRule []string

func (c choiceRule) Accepts(v string) bool { return slices.Contains(c, v) }

// scaleRule accepts a whole number from Min to Max.
type scaleRule struct{ Min, Max int }

func (s scaleRule) Accepts(v string) bool {
	n, err := strconv.Atoi(v)
	return err == nil && n >= s.Min && n <= s.Max && strconv.Itoa(n) == v
}

var profileQuestions = map[string]answerRule{
	QuestionConsider:  choiceRule{"first_choice", "seriously_consider", "might_consider", "would_not_consider"},
	QuestionFrequency: choiceRule{"weekly", "monthly", "occasional", "never"},
	QuestionFeeling:   scaleRule{Min: -3, Max: 3},
}

// ProfileAnswer is one saved answer.
type ProfileAnswer struct {
	UserID    string
	Question  string
	Value     string
	UpdatedAt time.Time
}

// ValidateProfileAnswers checks every question key and value; nothing is saved when any one is wrong.
func ValidateProfileAnswers(answers map[string]string) error {
	if len(answers) == 0 {
		return Validation(CodeInvalidInput, "send at least one answer")
	}
	for q, v := range answers {
		rule, ok := profileQuestions[q]
		if !ok {
			return Validation(CodeInvalidInput, "unknown question: "+q)
		}
		if !rule.Accepts(v) {
			return Validation(CodeInvalidInput, "that is not an answer to "+q)
		}
	}
	return nil
}
