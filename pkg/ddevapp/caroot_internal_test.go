package ddevapp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWithDdevCA(t *testing.T) {
	ca := []byte("-----BEGIN CERTIFICATE-----\nnew\n-----END CERTIFICATE-----\n")
	block := caBlockBegin + string(ca) + caBlockEnd

	got, changed := withDdevCA([]byte("public"), ca)
	require.True(t, changed)
	require.Equal(t, "public\n"+block, string(got))

	_, changed = withDdevCA(got, ca)
	require.False(t, changed, "a bundle that holds the CA should stay as it is")

	old := "public\n" + caBlockBegin + "-----BEGIN CERTIFICATE-----\nold\n-----END CERTIFICATE-----\n" + caBlockEnd + "rebuilt\n"
	got, changed = withDdevCA([]byte(old), ca)
	require.True(t, changed)
	require.Equal(t, "public\nrebuilt\n"+block, string(got), "a changed CA should replace the old block")
}
