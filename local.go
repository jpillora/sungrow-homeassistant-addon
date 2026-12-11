package main

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/jpillora/sungrow-go-sdk/pkg/sungrow"
)

func currentLocal(ctx context.Context, config sungrow.LocalConfig, deviceID string) (map[string]record, error) {
	client, err := sungrow.ConnectLocal(ctx, config)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	telemetry, err := client.ReadTelemetry(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]record{
		deviceID: {
			"device_name": "Sungrow local inverter",
			"point_data": []any{
				map[string]any{
					"point_id":   "5031",
					"point_name": "Total active power",
					"value":      json.Number(strconv.FormatUint(uint64(telemetry.ActivePowerWatts), 10)),
					"unit":       "W",
				},
				map[string]any{
					"point_id":   "5003",
					"point_name": "Yield today",
					"value":      json.Number(strconv.FormatFloat(telemetry.DailyYieldKWh, 'f', 1, 64)),
					"unit":       "kWh",
				},
			},
		},
	}, nil
}
