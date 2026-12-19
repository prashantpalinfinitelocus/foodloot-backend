package integration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func TestProfileAnswersSaveEditAndStayPerUser(t *testing.T) {
	e := newEnv(t)
	me, other := e.login(true), e.login(true)

	got, err := e.profile.Answers(e.ctx, me)
	require.NoError(t, err)
	assert.Empty(t, got, "nothing answered yet")

	got, err = e.profile.SaveAnswers(e.ctx, me, map[string]string{
		domain.QuestionConsider: "first_choice", domain.QuestionFrequency: "weekly", domain.QuestionFeeling: "2",
	})
	require.NoError(t, err)
	assert.Len(t, got, 3)

	got, err = e.profile.SaveAnswers(e.ctx, me, map[string]string{domain.QuestionFeeling: "-1"})
	require.NoError(t, err)
	assert.Equal(t, "-1", got[domain.QuestionFeeling], "an edit replaces the earlier answer")
	assert.Equal(t, "weekly", got[domain.QuestionFrequency], "the others stay")

	_, err = e.profile.SaveAnswers(e.ctx, me, map[string]string{domain.QuestionFeeling: "9", domain.QuestionFrequency: "never"})
	require.Error(t, err)
	got, _ = e.profile.Answers(e.ctx, me)
	assert.Equal(t, "weekly", got[domain.QuestionFrequency], "one bad answer saves nothing")

	got, err = e.profile.Answers(e.ctx, other)
	require.NoError(t, err)
	assert.Empty(t, got, "answers belong to one user")
}
