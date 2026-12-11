package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/jpillora/sungrow-go-sdk/pkg/sungrow"
)

type account struct {
	config sungrow.CloudConfig
	client *sungrow.Client
}

type record map[string]any

type currentAPI interface {
	Call(context.Context, sungrow.Endpoint, map[string]any) (json.RawMessage, error)
}

func (a *account) current(ctx context.Context) (map[string]record, error) {
	for attempt := 0; attempt < 2; attempt++ {
		if a.client == nil {
			client, err := sungrow.Login(ctx, a.config)
			if err != nil {
				return nil, err
			}
			a.client = client
		}
		devices, err := currentDevices(ctx, a.client, topicID(a.config.Username))
		if !errors.Is(err, sungrow.ErrSessionExpired) {
			return devices, err
		}
		a.client = nil
	}
	return nil, sungrow.ErrSessionExpired
}

func currentDevices(ctx context.Context, api currentAPI, accountID string) (map[string]record, error) {
	plants, err := listCurrent(ctx, api, sungrow.AppServiceGetPsList, nil, plantID)
	if err != nil {
		return nil, err
	}

	devices := make(map[string]record)
	for _, plant := range plants {
		args := map[string]any{"ps_id": plant["ps_id"]}
		for _, endpoint := range []sungrow.Endpoint{
			sungrow.AppServiceGetDeviceList,
			sungrow.AppServiceQueryDeviceList,
		} {
			rows, err := listCurrent(ctx, api, endpoint, args, deviceKey)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				id := "sungrow_" + topicID(accountID, plantID(plant), deviceKey(row))
				if devices[id] == nil {
					devices[id] = make(record)
				}
				for key, value := range row {
					if value != nil || devices[id][key] == nil {
						devices[id][key] = value
					}
				}
			}
		}
	}
	return devices, nil
}

func listCurrent(ctx context.Context, api currentAPI, endpoint sungrow.Endpoint, args map[string]any, key func(record) string) ([]record, error) {
	params := make(map[string]any, len(args)+1)
	maps.Copy(params, args)
	seen := make(map[string]bool)
	var rows []record
	for page := 1; ; page++ {
		if page > 1 {
			params["curPage"] = page
		}
		data, err := api.Call(ctx, endpoint, params)
		if err != nil {
			return nil, err
		}
		var envelope struct {
			Rows  json.RawMessage `json:"pageList"`
			Count json.Number     `json:"rowCount"`
		}
		if err := json.Unmarshal(data, &envelope); err != nil {
			return nil, fmt.Errorf("decode %s response: %w", endpoint, err)
		}
		if envelope.Rows == nil {
			return nil, fmt.Errorf("%s response is missing pageList", endpoint)
		}
		var pageRows []record
		decoder := json.NewDecoder(bytes.NewReader(envelope.Rows))
		decoder.UseNumber()
		if err := decoder.Decode(&pageRows); err != nil {
			return nil, fmt.Errorf("decode %s page: %w", endpoint, err)
		}
		before := len(rows)
		for _, row := range pageRows {
			id := key(row)
			if id == "" {
				return nil, fmt.Errorf("%s returned a row without an identifier", endpoint)
			}
			if !seen[id] {
				seen[id] = true
				rows = append(rows, row)
			}
		}
		if envelope.Count == "" {
			return rows, nil
		}
		count, err := envelope.Count.Int64()
		if err != nil || count < 0 {
			return nil, fmt.Errorf("%s returned an invalid rowCount", endpoint)
		}
		if int64(len(rows)) >= count {
			return rows, nil
		}
		if len(rows) == before {
			return nil, fmt.Errorf("%s stopped listing rows before rowCount", endpoint)
		}
	}
}

func plantID(row record) string {
	return textValue(row["ps_id"])
}

func deviceKey(row record) string {
	for _, field := range []string{"ps_key", "device_id", "sn"} {
		if value := textValue(row[field]); value != "" {
			return field + ":" + value
		}
	}
	return ""
}

func textValue(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	default:
		return ""
	}
}
