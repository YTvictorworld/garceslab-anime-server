package sessions

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeviceLabel(t *testing.T) {
	require.Equal(t, "LG TV", DeviceLabel("web", "Mozilla/5.0 (Web0S; Linux/SmartTV) AppleWebKit/537.36"))
	require.Equal(t, "Browser", DeviceLabel("web", "Mozilla/5.0 (X11; Linux x86_64)"))
	require.Equal(t, "Desktop app", DeviceLabel("denshi", ""))
	require.Equal(t, "Unknown device", DeviceLabel("", ""))
}
