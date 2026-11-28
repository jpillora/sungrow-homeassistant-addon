package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const supportURL = "https://github.com/jpillora/sungrow-homeassistant-addon"

type deviceConfig struct {
	Device       deviceInfo          `json:"dev"`
	Origin       map[string]string   `json:"o"`
	StateTopic   string              `json:"state_topic"`
	Availability []map[string]string `json:"availability"`
	Components   map[string]sensor   `json:"cmps"`
	QoS          int                 `json:"qos"`
}

type deviceInfo struct {
	Identifiers  []string `json:"ids"`
	Name         string   `json:"name"`
	Manufacturer string   `json:"mf"`
	Model        string   `json:"mdl,omitempty"`
	SerialNumber string   `json:"sn,omitempty"`
}

type sensor struct {
	Platform           string `json:"p"`
	Name               string `json:"name,omitempty"`
	UniqueID           string `json:"unique_id,omitempty"`
	ValueTemplate      string `json:"value_template,omitempty"`
	Unit               string `json:"unit_of_measurement,omitempty"`
	AttributesTopic    string `json:"json_attributes_topic,omitempty"`
	AttributesTemplate string `json:"json_attributes_template,omitempty"`
	EntityCategory     string `json:"entity_category,omitempty"`
}

type deviceState struct {
	Values        map[string]any `json:"values"`
	Properties    record         `json:"properties"`
	PropertyCount int            `json:"property_count"`
}

type deviceSnapshot struct {
	Config deviceConfig
	State  deviceState
}

func snapshot(id string, properties record, availabilityTopic string) deviceSnapshot {
	topic := stateTopic(id)
	result := deviceSnapshot{
		Config: deviceConfig{
			Device: deviceInfo{
				Identifiers:  []string{id},
				Name:         firstText(properties["device_name"], properties["type_name"], properties["sn"], "Sungrow device"),
				Manufacturer: firstText(properties["factory_name"], "Sungrow"),
				Model:        firstText(properties["device_model_code"], properties["device_model"]),
				SerialNumber: textValue(properties["sn"]),
			},
			Origin:       map[string]string{"name": "Sungrow iSolarCloud", "sw": version, "url": supportURL},
			StateTopic:   topic,
			Availability: []map[string]string{{"topic": availabilityTopic}},
			Components: map[string]sensor{"device_data": {
				Platform:           "sensor",
				Name:               "Device data",
				UniqueID:           id + "_device_data",
				ValueTemplate:      "{{ value_json.property_count }}",
				AttributesTopic:    topic,
				AttributesTemplate: "{{ value_json.properties | to_json }}",
				EntityCategory:     "diagnostic",
			}},
			QoS: 1,
		},
		State: deviceState{
			Values:        make(map[string]any),
			Properties:    properties,
			PropertyCount: len(properties),
		},
	}
	for name, value := range properties {
		if points, ok := value.([]any); name == "point_data" && ok {
			result.addPoints(points)
		} else {
			result.addProperty("/"+pointerPart(name), fieldName(name), "", value)
		}
	}
	return result
}

func (snapshot *deviceSnapshot) addPoints(points []any) {
	used := make(map[string]bool)
	for index, value := range points {
		point, ok := value.(map[string]any)
		if !ok {
			snapshot.addProperty("/point_data/"+strconv.Itoa(index), fmt.Sprintf("Point %d", index+1), "", value)
			continue
		}
		id := firstText(point["point_id"], point["point_name"], strconv.Itoa(index))
		if suffix := strings.TrimPrefix(id, "p"); suffix != id {
			if _, err := strconv.ParseUint(suffix, 10, 64); err == nil {
				id = suffix
			}
		}
		path := "/points/" + pointerPart(id) + "/" + pointerPart(textValue(point["code_id"]))
		if used[path] {
			path += "/" + strconv.Itoa(index)
		}
		used[path] = true
		name := firstText(point["point_name"], point["alias_point_name"], "Point "+id)
		snapshot.addProperty(path, name, textValue(point["unit"]), point["value"])
	}
}

func (snapshot *deviceSnapshot) addProperty(path, name, unit string, value any) {
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			itemUnit := ""
			if key == "value" {
				itemUnit = textValue(value["unit"])
			}
			snapshot.addProperty(path+"/"+pointerPart(key), name+" "+fieldName(key), itemUnit, item)
		}
	case []any:
		for index, item := range value {
			snapshot.addProperty(path+"/"+strconv.Itoa(index), fmt.Sprintf("%s %d", name, index+1), unit, item)
		}
	default:
		id := "property_" + topicID(path)
		snapshot.Config.Components[id] = sensor{
			Platform:      "sensor",
			Name:          name,
			UniqueID:      snapshot.Config.Device.Identifiers[0] + "_" + id,
			ValueTemplate: fmt.Sprintf("{{ value_json['values'][%q] }}", id),
			Unit:          unit,
		}
		snapshot.State.Values[id] = sensorValue(value, unit)
	}
}

func sensorValue(value any, unit string) any {
	if unit != "" {
		number, err := strconv.ParseFloat(textValue(value), 64)
		if err != nil || math.IsInf(number, 0) || math.IsNaN(number) {
			return nil
		}
	}
	if value, ok := value.(string); ok && utf8.RuneCountInString(value) > 255 {
		return string([]rune(value)[:255])
	}
	return value
}

func firstText(values ...any) string {
	for _, value := range values {
		if text := strings.TrimSpace(textValue(value)); text != "" {
			return text
		}
	}
	return ""
}

func fieldName(key string) string {
	if key == "" {
		return "Unnamed property"
	}
	return strings.ReplaceAll(key, "_", " ")
}

func pointerPart(key string) string {
	return strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func topicID(parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(hash, "%d:%s", len(part), part)
	}
	return hex.EncodeToString(hash.Sum(nil)[:12])
}

func discoveryTopic(id string) string { return "homeassistant/device/" + id + "/config" }
func stateTopic(id string) string     { return "sungrow/" + id + "/state" }
