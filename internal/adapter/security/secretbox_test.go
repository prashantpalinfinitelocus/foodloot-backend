package security

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSecretBoxRoundTripsAndHidesTheValue(t *testing.T) {
	box, err := NewSecretBox("a-long-enough-secret")
	require.NoError(t, err)
	sealed, err := box.Seal("qsr-access-key")
	require.NoError(t, err)
	assert.NotContains(t, sealed, "qsr-access-key")
	again, _ := box.Seal("qsr-access-key")
	assert.NotEqual(t, sealed, again, "a fresh nonce every time")

	plain, err := box.Open(sealed)
	require.NoError(t, err)
	assert.Equal(t, "qsr-access-key", plain)

	other, _ := NewSecretBox("a-different-secret")
	_, err = other.Open(sealed)
	assert.Error(t, err, "another key cannot open it")
	_, err = box.Open("not base64!")
	assert.Error(t, err)
	_, err = NewSecretBox("")
	assert.Error(t, err)
}
