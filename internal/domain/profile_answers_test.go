package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateProfileAnswers(t *testing.T) {
	cases := []struct {
		name    string
		in      map[string]string
		wantErr bool
	}{
		{"all three", map[string]string{QuestionConsider: "first_choice", QuestionFrequency: "weekly", QuestionFeeling: "2"}, false},
		{"one only", map[string]string{QuestionFeeling: "-3"}, false},
		{"empty", map[string]string{}, true},
		{"unknown question", map[string]string{"colour": "red"}, true},
		{"bad choice", map[string]string{QuestionConsider: "maybe"}, true},
		{"scale too high", map[string]string{QuestionFeeling: "4"}, true},
		{"scale not a number", map[string]string{QuestionFeeling: "love"}, true},
		{"scale padded", map[string]string{QuestionFeeling: "02"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateProfileAnswers(c.in)
			assert.Equal(t, c.wantErr, err != nil)
		})
	}
}
