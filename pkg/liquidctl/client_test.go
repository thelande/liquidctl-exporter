package liquidctl

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeScript dispatches on the liquidctl subcommand: "list", "status" or
// "initialize". Each command has a configurable output file and exit code,
// and every invocation appends its arguments to an args log so tests can
// assert on the command line liquidctl was called with.
const fakeScript = `#!/bin/sh
printf '%s\n' "$*" >> "$LIQUIDCTL_TEST_ARGS_FILE"
case "$*" in
	*"list --json")
		cat "$LIQUIDCTL_TEST_LIST_FILE"
		exit "${LIQUIDCTL_TEST_LIST_EXIT:-0}"
		;;
	*"status --json")
		cat "$LIQUIDCTL_TEST_STATUS_FILE"
		exit "${LIQUIDCTL_TEST_STATUS_EXIT:-0}"
		;;
	*"initialize --json")
		cat "$LIQUIDCTL_TEST_INITIALIZE_FILE"
		exit "${LIQUIDCTL_TEST_INITIALIZE_EXIT:-0}"
		;;
	*)
		echo "unexpected liquidctl arguments: $*" >&2
		exit 2
		;;
esac
`

// fakeLiquidCtl installs a fake `liquidctl` executable on PATH for the
// lifetime of the test.
type fakeLiquidCtl struct {
	outputFiles map[string]string
	exitEnvVars map[string]string
	argsFile    string
}

func newFakeLiquidCtl(t *testing.T) *fakeLiquidCtl {
	t.Helper()

	dir := t.TempDir()

	scriptPath := filepath.Join(dir, "liquidctl")
	require.NoError(t, os.WriteFile(scriptPath, []byte(fakeScript), 0o755))

	f := &fakeLiquidCtl{
		outputFiles: make(map[string]string),
		exitEnvVars: make(map[string]string),
		argsFile:    filepath.Join(dir, "args.log"),
	}

	for _, command := range []string{"list", "status", "initialize"} {
		outputPath := filepath.Join(dir, command+"-output.json")
		require.NoError(t, os.WriteFile(outputPath, nil, 0o644))
		f.outputFiles[command] = outputPath

		exitEnv := "LIQUIDCTL_TEST_" + strings.ToUpper(command) + "_EXIT"
		t.Setenv(exitEnv, "0")
		f.exitEnvVars[command] = exitEnv

		t.Setenv("LIQUIDCTL_TEST_"+strings.ToUpper(command)+"_FILE", outputPath)
	}
	t.Setenv("LIQUIDCTL_TEST_ARGS_FILE", f.argsFile)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return f
}

// SetOutput sets the JSON output the fake returns for the given subcommand.
func (f *fakeLiquidCtl) SetOutput(t *testing.T, command, output string) {
	t.Helper()
	require.NoError(t, os.WriteFile(f.outputFiles[command], []byte(output), 0o644))
}

// SetExit sets the exit code the fake returns for the given subcommand.
func (f *fakeLiquidCtl) SetExit(t *testing.T, command string, code int) {
	t.Helper()
	t.Setenv(f.exitEnvVars[command], strconv.Itoa(code))
}

// Args returns the arguments of every fake invocation, in order.
func (f *fakeLiquidCtl) Args(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(f.argsFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		require.NoError(t, err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	return lines
}

const listFixture = `[
	{
		"bus": "1",
		"address": "0x36",
		"description": "Kraken2 Asetek 690L",
		"vendor_id": 1370,
		"product_id": 32944,
		"release_number": 256,
		"serial_number": "3207A3C18008",
		"driver": "kraken2",
		"experimental": false
	}
]`

func TestNewLiquidCtl(t *testing.T) {
	t.Parallel()
	is := assert.New(t)

	client := NewLiquidCtl()

	require.NotNil(t, client)
	is.NotNil(client.Logger)
}

func TestListDevices(t *testing.T) {
	t.Run("returns parsed devices", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "list", listFixture)

		devices, err := NewLiquidCtl().ListDevices()
		require.NoError(t, err)
		is := assert.New(t)

		require.Len(t, devices, 1)
		is.Equal("1", devices[0].Bus)
		is.Equal("0x36", devices[0].Address)
		is.Equal("Kraken2 Asetek 690L", devices[0].Description)
		is.Equal(1370, devices[0].VendorID)
		is.Equal(32944, devices[0].ProductID)
		is.Equal(256, devices[0].ReleaseNumber)
		is.Equal("3207A3C18008", devices[0].SerialNumber)
		is.Equal("kraken2", devices[0].Driver)
		is.False(devices[0].Experimental)
	})

	t.Run("returns empty list for no devices", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "list", `[]`)

		devices, err := NewLiquidCtl().ListDevices()
		require.NoError(t, err)
		assert.Empty(t, devices)
	})

	t.Run("propagates command failure", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetExit(t, "list", 1)

		devices, err := NewLiquidCtl().ListDevices()
		is := assert.New(t)

		is.Error(err)
		is.Nil(devices)
	})

	t.Run("appends the json flag", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "list", `[]`)

		_, err := NewLiquidCtl().ListDevices()
		require.NoError(t, err)
		is := assert.New(t)

		args := fake.Args(t)
		require.Len(t, args, 1)
		is.Equal("list --json", args[0])
	})

	t.Run("invalid JSON currently returns no devices and no error", func(t *testing.T) {
		// Documents current behavior: ListDevices ignores the
		// json.Unmarshal error, so malformed output yields nil devices.
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "list", `not-json`)

		devices, err := NewLiquidCtl().ListDevices()
		is := assert.New(t)

		is.NoError(err)
		is.Nil(devices)
	})
}

func TestGetDevice(t *testing.T) {
	const statusFixture = `[
	{
		"bus": "1",
		"address": "0x36",
		"description": "Kraken2 Asetek 690L",
		"status": [
			{"key": "sync temp", "value": 24.5, "unit": "\u00b0C"}
		]
	}
]`

	t.Run("returns parsed status", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "status", statusFixture)

		status, err := NewLiquidCtl().GetDevice("1", "0x36")
		require.NoError(t, err)
		is := assert.New(t)

		is.Equal("1", status.Bus)
		is.Equal("0x36", status.Address)
		require.Len(t, status.Status, 1)
		is.Equal("sync temp", status.Status[0].Key)
		is.Equal("\u00b0C", status.Status[0].Unit)
		require.NotNil(t, status.Status[0].Value)
		require.NotNil(t, status.Status[0].Value.Float)
		is.InDelta(24.5, *status.Status[0].Value.Float, 1e-9)
	})

	t.Run("passes bus and address through", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "status", statusFixture)

		_, err := NewLiquidCtl().GetDevice("2", "0x48")
		require.NoError(t, err)
		is := assert.New(t)

		args := fake.Args(t)
		require.Len(t, args, 1)
		is.Equal("--bus 2 --address 0x48 status --json", args[0])
	})

	t.Run("errors when no devices are returned", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "status", `[]`)

		status, err := NewLiquidCtl().GetDevice("1", "0x36")
		is := assert.New(t)

		is.Error(err)
		is.ErrorContains(err, "incorrect number of devices returned: 0")
		is.Nil(status)
	})

	t.Run("errors when multiple devices are returned", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "status", `[{}, {}]`)

		status, err := NewLiquidCtl().GetDevice("1", "0x36")
		is := assert.New(t)

		is.Error(err)
		is.ErrorContains(err, "incorrect number of devices returned: 2")
		is.Nil(status)
	})

	t.Run("propagates command failure", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetExit(t, "status", 1)

		status, err := NewLiquidCtl().GetDevice("1", "0x36")
		is := assert.New(t)

		is.Error(err)
		is.Nil(status)
	})
}

func TestGetAttributes(t *testing.T) {
	const initFixture = `[
	{
		"bus": "1",
		"address": "0x36",
		"description": "Kraken2 Asetek 690L",
		"status": [
			{"key": "color", "value": 1, "unit": "index"}
		]
	}
]`

	t.Run("returns parsed attributes", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "initialize", initFixture)

		attributes, err := NewLiquidCtl().GetAttributes("1", "0x36")
		require.NoError(t, err)
		is := assert.New(t)

		is.Equal("1", attributes.Bus)
		require.Len(t, attributes.Status, 1)
		is.Equal("color", attributes.Status[0].Key)
		is.Equal("index", attributes.Status[0].Unit)
		require.NotNil(t, attributes.Status[0].Value)
		require.NotNil(t, attributes.Status[0].Value.Integer)
		is.Equal(int64(1), *attributes.Status[0].Value.Integer)
	})

	t.Run("passes bus and address through", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "initialize", initFixture)

		_, err := NewLiquidCtl().GetAttributes("1", "0x36")
		require.NoError(t, err)
		is := assert.New(t)

		args := fake.Args(t)
		require.Len(t, args, 1)
		is.Equal("--bus 1 --address 0x36 initialize --json", args[0])
	})

	t.Run("errors when no devices are returned", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetOutput(t, "initialize", `[]`)

		attributes, err := NewLiquidCtl().GetAttributes("1", "0x36")
		is := assert.New(t)

		is.Error(err)
		is.ErrorContains(err, "incorrect number of devices returned: 0")
		is.Nil(attributes)
	})

	t.Run("propagates command failure", func(t *testing.T) {
		fake := newFakeLiquidCtl(t)
		fake.SetExit(t, "initialize", 1)

		attributes, err := NewLiquidCtl().GetAttributes("1", "0x36")
		is := assert.New(t)

		is.Error(err)
		is.Nil(attributes)
	})
}
