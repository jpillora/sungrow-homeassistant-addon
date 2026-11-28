package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type mqttService struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	SSL      bool   `json:"ssl"`
}

func supervisorMQTT(ctx context.Context, token string) (mqttService, error) {
	if token == "" {
		return mqttService{}, errors.New("the Home Assistant Supervisor token is missing")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://supervisor/services/mqtt", nil)
	if err != nil {
		return mqttService{}, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return mqttService{}, fmt.Errorf("get Supervisor MQTT service: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return mqttService{}, fmt.Errorf("Supervisor MQTT service returned HTTP %d", response.StatusCode)
	}
	var envelope struct {
		Result string      `json:"result"`
		Data   mqttService `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil {
		return mqttService{}, fmt.Errorf("decode Supervisor MQTT service: %w", err)
	}
	if envelope.Result != "ok" || envelope.Data.Host == "" || envelope.Data.Port < 1 || envelope.Data.Port > 65535 {
		return mqttService{}, errors.New("the Supervisor MQTT service is unavailable")
	}
	return envelope.Data, nil
}

type publisher struct {
	client      mqtt.Client
	statusTopic string
	indexPath   string
	known       map[string][]string
	configs     map[string][sha256.Size]byte
	connections atomic.Uint64
	generation  uint64
}

func connectPublisher(ctx context.Context, broker mqttService, accountID, indexPath string) (*publisher, error) {
	known, err := readIndex(indexPath)
	if err != nil {
		return nil, err
	}
	p := &publisher{
		indexPath:   indexPath,
		statusTopic: "sungrow/" + accountID + "/status",
		known:       known,
	}
	scheme := "tcp"
	if broker.SSL {
		scheme = "tls"
	}
	options := mqtt.NewClientOptions().
		AddBroker(scheme+"://"+net.JoinHostPort(broker.Host, strconv.Itoa(broker.Port))).
		SetClientID("sungrow-"+accountID).
		SetUsername(broker.Username).
		SetPassword(broker.Password).
		SetConnectTimeout(10*time.Second).
		SetConnectRetry(true).
		SetAutoReconnect(true).
		SetWriteTimeout(10*time.Second).
		SetWill(p.statusTopic, "offline", 1, true).
		SetOnConnectHandler(func(mqtt.Client) { p.connections.Add(1) })
	p.client = mqtt.NewClient(options)
	if err := waitMQTT(ctx, p.client.Connect()); err != nil {
		return nil, fmt.Errorf("connect to MQTT: %w", err)
	}
	if err := p.availability(ctx, "offline"); err != nil {
		p.client.Disconnect(250)
		return nil, err
	}
	return p, nil
}

func (p *publisher) sync(ctx context.Context, devices map[string]record) error {
	if generation := p.connections.Load(); generation != p.generation || p.configs == nil {
		p.configs = make(map[string][sha256.Size]byte)
		p.generation = generation
	}

	snapshots := make(map[string]deviceSnapshot, len(devices))
	next := make(map[string][]string, len(devices))
	pending := maps.Clone(p.known)
	for id, properties := range devices {
		current := snapshot(id, properties, p.statusTopic)
		snapshots[id] = current
		next[id] = slices.Sorted(maps.Keys(current.Config.Components))
		components := slices.Concat(p.known[id], next[id])
		slices.Sort(components)
		pending[id] = slices.Compact(components)
	}
	// Record intended topics before publishing so a restart can clean up partial updates.
	if err := p.saveIndex(pending); err != nil {
		return err
	}
	for id, current := range snapshots {
		if err := p.publishSnapshot(ctx, id, current); err != nil {
			return err
		}
	}
	for id := range p.known {
		if _, present := next[id]; present {
			continue
		}
		if err := p.publish(ctx, discoveryTopic(id), []byte{}); err != nil {
			return err
		}
		if err := p.publish(ctx, stateTopic(id), []byte{}); err != nil {
			return err
		}
		delete(p.configs, id)
	}
	if err := p.saveIndex(next); err != nil {
		return err
	}
	return p.availability(ctx, "online")
}

func (p *publisher) publishSnapshot(ctx context.Context, id string, current deviceSnapshot) error {
	config, err := json.Marshal(current.Config)
	if err != nil {
		return fmt.Errorf("encode MQTT device configuration: %w", err)
	}
	var removal map[string]sensor
	for _, component := range p.known[id] {
		if _, present := current.Config.Components[component]; present {
			continue
		}
		if removal == nil {
			removal = maps.Clone(current.Config.Components)
		}
		removal[component] = sensor{Platform: "sensor"}
	}
	if removal != nil {
		transition := current.Config
		transition.Components = removal
		payload, err := json.Marshal(transition)
		if err != nil {
			return err
		}
		if err := p.publish(ctx, discoveryTopic(id), payload); err != nil {
			return err
		}
	}
	digest := sha256.Sum256(config)
	if last, ok := p.configs[id]; !ok || last != digest || removal != nil {
		if err := p.publish(ctx, discoveryTopic(id), config); err != nil {
			return err
		}
		p.configs[id] = digest
	}
	state, err := json.Marshal(current.State)
	if err != nil {
		return fmt.Errorf("encode current MQTT state: %w", err)
	}
	return p.publish(ctx, current.Config.StateTopic, state)
}

func (p *publisher) availability(ctx context.Context, state string) error {
	return p.publish(ctx, p.statusTopic, []byte(state))
}

func (p *publisher) publish(ctx context.Context, topic string, payload []byte) error {
	if !p.client.IsConnectionOpen() {
		return errors.New("MQTT is disconnected")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := waitMQTT(ctx, p.client.Publish(topic, 1, true, payload)); err != nil {
		return fmt.Errorf("publish MQTT topic %s: %w", topic, err)
	}
	return nil
}

func (p *publisher) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = p.availability(ctx, "offline")
	p.client.Disconnect(250)
}

func waitMQTT(ctx context.Context, token mqtt.Token) error {
	select {
	case <-token.Done():
		return token.Error()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func readIndex(path string) (map[string][]string, error) {
	result := make(map[string][]string)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read MQTT discovery index: %w", err)
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("decode MQTT discovery index: %w", err)
	}
	if result == nil {
		return make(map[string][]string), nil
	}
	return result, nil
}

func (p *publisher) saveIndex(next map[string][]string) error {
	if reflect.DeepEqual(next, p.known) {
		return nil
	}
	file, err := os.CreateTemp(filepath.Dir(p.indexPath), "discovery-*.tmp")
	if err != nil {
		return fmt.Errorf("create MQTT discovery index: %w", err)
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(next)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write MQTT discovery index: %w", err)
	}
	if err := os.Rename(file.Name(), p.indexPath); err != nil {
		return fmt.Errorf("replace MQTT discovery index: %w", err)
	}
	p.known = next
	return nil
}
