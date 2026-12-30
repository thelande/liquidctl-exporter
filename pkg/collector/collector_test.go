package collector

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thelande/liquidctl-exporter/pkg/liquidctl"
)

// fakeScript dispatches on the liquidctl subcommand: "list", "status" or
// "initialize". Each command has a configurable output file and exit code,
// mirroring the fake used in the liquidctl package tests.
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
}

func newFakeLiquidCtl(t *testing.T) *fakeLiquidCtl {
	t.Helper()

	dir := t.TempDir()

	scriptPath := filepath.Join(dir, "liquidctl")
	require.NoError(t, os.WriteFile(scriptPath, []byte(fakeScript), 0o755))

	f := &fakeLiquidCtl{
		outputFiles: make(map[string]string),
		exitEnvVars: make(map[string]string),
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
	t.Setenv("LIQUIDCTL_TEST_ARGS_FILE", filepath.Join(dir, "args.log"))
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

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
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

func newTestCollector() Collector {
	return Collector{
		Logger:    testLogger(),
		LiquidCtl: liquidctl.NewLiquidCtl(),
	}
}

func TestNewCollector(t *testing.T) {
	t.Parallel()
	is := assert.New(t)

	c := NewCollector(testLogger())

	is.NotNil(c.Logger)
	is.NotNil(c.LiquidCtl)
}

func TestCollectorDescribe(t *testing.T) {
	t.Parallel()
	is := assert.New(t)

	c := newTestCollector()

	ch := make(chan *prometheus.Desc, 10)
	c.Describe(ch)
	close(ch)

	var descs []string
	for d := range ch {
		descs = append(descs, d.String())
	}

	is.Len(descs, 5)
	joined := strings.Join(descs, "\n")
	for _, name := range []string{
		"liquidctl_up",
		"liquidctl_meta_info",
		"liquidctl_attributes_info",
		"liquidctl_fan_speed_rpm",
		"liquidctl_temperature_celsius",
	} {
		is.Contains(joined, name)
	}
}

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

const statusFixture = `[
	{
		"bus": "1",
		"address": "0x36",
		"description": "Kraken2 Asetek 690L",
		"status": [
			{"key": "sync temp", "value": 24.5, "unit": "\u00b0C"},
			{"key": "fan 1 speed", "value": 1200, "unit": "rpm"},
			{"key": "load", "value": 5, "unit": "%"}
		]
	}
]`

func gather(t *testing.T, c Collector) map[string]*dto.MetricFamily {
	t.Helper()

	registry := prometheus.NewRegistry()
	registry.MustRegister(c)
	families, err := registry.Gather()
	require.NoError(t, err)

	byName := make(map[string]*dto.MetricFamily)
	for _, f := range families {
		byName[f.GetName()] = f
	}
	return byName
}

func labelsOf(m *dto.Metric) map[string]string {
	out := make(map[string]string)
	for _, l := range m.GetLabel() {
		out[l.GetName()] = l.GetValue()
	}
	return out
}

func TestCollectorCollect(t *testing.T) {
	fake := newFakeLiquidCtl(t)
	fake.SetOutput(t, "list", listFixture)
	fake.SetOutput(t, "initialize", initFixture)
	fake.SetOutput(t, "status", statusFixture)

	c := newTestCollector()

	// Sanity: Describe and Collect agree on the descriptors emitted.
	problems, lintErr := testutil.CollectAndLint(c)
	require.NoError(t, lintErr)
	require.Empty(t, problems)

	families := gather(t, c)
	is := assert.New(t)

	up := families["liquidctl_up"]
	require.NotNil(t, up)
	require.Len(t, up.GetMetric(), 1)
	is.Equal(1.0, up.GetMetric()[0].GetGauge().GetValue())

	meta := families["liquidctl_meta_info"]
	require.NotNil(t, meta)
	require.Len(t, meta.GetMetric(), 1)
	is.Equal(1.0, meta.GetMetric()[0].GetGauge().GetValue())
	is.Equal(map[string]string{
		"bus":            "1",
		"address":        "0x36",
		"description":    "Kraken2 Asetek 690L",
		"vendor_id":      "0x55a",
		"product_id":     "0x80b0",
		"release_number": "0x100",
		"serial_number":  "3207A3C18008",
		"driver":         "kraken2",
	}, labelsOf(meta.GetMetric()[0]))

	attributes := families["liquidctl_attributes_info"]
	require.NotNil(t, attributes)
	require.Len(t, attributes.GetMetric(), 1)
	is.Equal(1.0, attributes.GetMetric()[0].GetGauge().GetValue())
	is.Equal(map[string]string{
		"bus":     "1",
		"address": "0x36",
		"key":     "color",
		"value":   "1",
		"unit":    "index",
	}, labelsOf(attributes.GetMetric()[0]))

	temperature := families["liquidctl_temperature_celsius"]
	require.NotNil(t, temperature)
	require.Len(t, temperature.GetMetric(), 1)
	is.Equal(24.5, temperature.GetMetric()[0].GetGauge().GetValue())
	is.Equal("sync temp", labelsOf(temperature.GetMetric()[0])["key"])

	fanSpeed := families["liquidctl_fan_speed_rpm"]
	require.NotNil(t, fanSpeed)
	require.Len(t, fanSpeed.GetMetric(), 1)
	is.Equal(1200.0, fanSpeed.GetMetric()[0].GetGauge().GetValue())
	is.Equal("fan 1 speed", labelsOf(fanSpeed.GetMetric()[0])["key"])

	// The "%" unit is not a known sensor unit and must be skipped:
	// exactly one fan speed and one temperature metric were emitted.
	is.Equal(map[string]string{
		"bus":     "1",
		"address": "0x36",
		"key":     "fan 1 speed",
	}, labelsOf(fanSpeed.GetMetric()[0]))
}

func TestCollectorCollectUpIsZeroWhenListFails(t *testing.T) {
	fake := newFakeLiquidCtl(t)
	fake.SetExit(t, "list", 1)

	c := newTestCollector()
	families := gather(t, c)
	is := assert.New(t)

	up := families["liquidctl_up"]
	require.NotNil(t, up)
	require.Len(t, up.GetMetric(), 1)
	is.Equal(0.0, up.GetMetric()[0].GetGauge().GetValue())

	is.NotContains(families, "liquidctl_meta_info")
	is.NotContains(families, "liquidctl_attributes_info")
	is.NotContains(families, "liquidctl_temperature_celsius")
	is.NotContains(families, "liquidctl_fan_speed_rpm")
}

func TestCollectorCollectSkipsDeviceWhenAttributesFail(t *testing.T) {
	fake := newFakeLiquidCtl(t)
	fake.SetOutput(t, "list", listFixture)
	fake.SetExit(t, "initialize", 1)

	c := newTestCollector()
	families := gather(t, c)
	is := assert.New(t)

	up := families["liquidctl_up"]
	require.NotNil(t, up)
	require.Len(t, up.GetMetric(), 1)
	is.Equal(1.0, up.GetMetric()[0].GetGauge().GetValue())

	// The device is still reported, but attribute and sensor collection
	// is skipped for it.
	is.Contains(families, "liquidctl_meta_info")
	is.NotContains(families, "liquidctl_attributes_info")
	is.NotContains(families, "liquidctl_temperature_celsius")
	is.NotContains(families, "liquidctl_fan_speed_rpm")
}

func TestCollectorCollectSkipsSensorsWhenStatusFails(t *testing.T) {
	fake := newFakeLiquidCtl(t)
	fake.SetOutput(t, "list", listFixture)
	fake.SetOutput(t, "initialize", initFixture)
	fake.SetExit(t, "status", 1)

	c := newTestCollector()
	families := gather(t, c)
	is := assert.New(t)

	is.Equal(1.0, families["liquidctl_up"].GetMetric()[0].GetGauge().GetValue())
	is.Contains(families, "liquidctl_meta_info")
	is.Contains(families, "liquidctl_attributes_info")
	is.NotContains(families, "liquidctl_temperature_celsius")
	is.NotContains(families, "liquidctl_fan_speed_rpm")
}

func TestCollectorCollectEmptyDeviceList(t *testing.T) {
	fake := newFakeLiquidCtl(t)
	fake.SetOutput(t, "list", `[]`)

	c := newTestCollector()
	families := gather(t, c)
	is := assert.New(t)

	up := families["liquidctl_up"]
	require.NotNil(t, up)
	require.Len(t, up.GetMetric(), 1)
	is.Equal(1.0, up.GetMetric()[0].GetGauge().GetValue())

	is.NotContains(families, "liquidctl_meta_info")
}
