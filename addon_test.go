package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jpillora/sungrow-go-sdk/pkg/sungrow"
)

type testAPI func(context.Context, sungrow.Endpoint, map[string]any) (json.RawMessage, error)

func (call testAPI) Call(ctx context.Context, endpoint sungrow.Endpoint, params map[string]any) (json.RawMessage, error) {
	return call(ctx, endpoint, params)
}

func TestCurrentDevicesUsesCurrentPages(t *testing.T) {
	requests := []struct {
		endpoint sungrow.Endpoint
		params   map[string]any
		response string
	}{
		{sungrow.AppServiceGetPsList, map[string]any{}, `{"rowCount":"2","pageList":[{"ps_id":"11"}]}`},
		{sungrow.AppServiceGetPsList, map[string]any{"curPage": 2}, `{"rowCount":2,"pageList":[{"ps_id":12}]}`},
		{sungrow.AppServiceGetDeviceList, map[string]any{"ps_id": "11"}, `{"rowCount":1,"pageList":[{"ps_key":"11_a","sn":"one","online":false,"old":1}]}`},
		{sungrow.AppServiceQueryDeviceList, map[string]any{"ps_id": "11"}, `{"pageList":[{"ps_key":"11_a","old":2,"point_data":[{"point_id":1,"value":0,"unit":"W"}]}]}`},
		{sungrow.AppServiceGetDeviceList, map[string]any{"ps_id": json.Number("12")}, `{"pageList":[{"ps_key":"12_b","sn":"two"}]}`},
		{sungrow.AppServiceQueryDeviceList, map[string]any{"ps_id": json.Number("12")}, `{"pageList":[{"ps_key":"12_b","custom":{"value":36,"source":"test"}}]}`},
	}
	index := 0
	api := testAPI(func(_ context.Context, endpoint sungrow.Endpoint, params map[string]any) (json.RawMessage, error) {
		if index >= len(requests) {
			t.Fatalf("unexpected request to %s", endpoint)
		}
		want := requests[index]
		index++
		if endpoint != want.endpoint || !reflect.DeepEqual(params, want.params) {
			t.Fatalf("request %d = %s %#v, want %s %#v", index, endpoint, params, want.endpoint, want.params)
		}
		return json.RawMessage(want.response), nil
	})

	devices, err := currentDevices(context.Background(), api, "test-account")
	if err != nil {
		t.Fatal(err)
	}
	if index != len(requests) || len(devices) != 2 {
		t.Fatalf("saw %d requests and %d devices", index, len(devices))
	}
	first := devices["sungrow_"+topicID("test-account", "11", "ps_key:11_a")]
	if first["sn"] != "one" || first["online"] != false || first["old"] != json.Number("2") || first["point_data"] == nil {
		t.Fatalf("inventory and readings did not merge: %#v", first)
	}
	second := devices["sungrow_"+topicID("test-account", "12", "ps_key:12_b")]
	if second["sn"] != "two" || second["custom"] == nil {
		t.Fatalf("second device = %#v", second)
	}
}

func TestSnapshotPreservesPropertiesAndStablePoints(t *testing.T) {
	points := []any{
		map[string]any{"point_id": json.Number("13003"), "point_name": "PV output", "unit": "W", "value": json.Number("0"), "point_sign": "extra metadata"},
		map[string]any{"point_id": "p13004", "point_name": "Battery", "unit": "%", "value": "--"},
	}
	long := strings.Repeat("é", 270)
	properties := record{
		"device_name": "Inverter",
		"enabled":     false,
		"custom":      map[string]any{"n": json.Number("42"), "raw_text": long, "unknown": nil},
		"point_data":  points,
	}
	published := snapshot("sungrow_test", properties, "sungrow/test/status")
	if !reflect.DeepEqual(published.State.Properties, properties) || published.State.PropertyCount != len(properties) {
		t.Fatal("device attributes lost raw values")
	}
	values := published.State.Values
	property := func(path string) any { return values["property_"+topicID(path)] }
	if property("/enabled") != false || property("/custom/n") != json.Number("42") || property("/custom/unknown") != nil {
		t.Fatalf("scalar fields were lost: %#v", values)
	}
	if property("/custom/raw_text") != strings.Repeat("é", 255) || property("/points/13003/") != json.Number("0") || property("/points/13004/") != nil {
		t.Fatalf("sensor representations = %#v", values)
	}
	pointComponent := published.Config.Components["property_"+topicID("/points/13003/")]
	if pointComponent.Name != "PV output" || pointComponent.Unit != "W" || published.Config.Components["device_data"].AttributesTopic != published.Config.StateTopic {
		t.Fatalf("invalid device discovery: %#v", published.Config)
	}
	properties["point_data"] = []any{points[1], map[string]any{
		"point_id": "p13003", "point_name": "PV output", "unit": "W", "value": "0",
	}}
	if updated := snapshot("sungrow_test", properties, "sungrow/test/status"); !reflect.DeepEqual(updated.Config, published.Config) {
		t.Fatal("point order or numeric ID representation changed discovery")
	}
}

func TestReadOptions(t *testing.T) {
	for _, test := range []struct {
		name, body, address string
		interval            int64
	}{
		{"default interval", `{"username":"test","password":"test"}`, "", 60},
		{"configured interval", `{"username":"test","password":"test","poll_interval":7}`, "", 7},
		{"invalid interval", `{"username":"test","password":"test","poll_interval":0}`, "", 0},
		{"explicit default port", `{"local_address":"192.0.2.1:502"}`, "192.0.2.1:502", 60},
		{"omitted port", `{"local_address":"192.0.2.1"}`, "192.0.2.1:502", 60},
		{"custom port", `{"local_address":"192.0.2.1:1502"}`, "192.0.2.1:1502", 60},
		{"empty port", `{"local_address":"192.0.2.1:"}`, "", 0},
		{"cloud without credentials", `{}`, "", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "options.json")
			if err := os.WriteFile(path, []byte(test.body), 0600); err != nil {
				t.Fatal(err)
			}
			config, err := readOptions(path)
			if (err == nil) != (test.interval != 0) || config.PollInterval != test.interval || config.LocalAddress != test.address {
				t.Fatalf("interval = %d, local address = %q, error = %v", config.PollInterval, config.LocalAddress, err)
			}
		})
	}
}
