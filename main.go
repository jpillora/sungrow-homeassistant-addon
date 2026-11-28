package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jpillora/sungrow-go-sdk/pkg/sungrow"
)

const dataDir = "/data"

var version = "dev"

type options struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	PollInterval int64  `json:"poll_interval"`
	Host         string `json:"host"`
	AppKey       string `json:"app_key"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	config, err := readOptions(dataDir + "/options.json")
	if err != nil {
		return err
	}
	broker, err := supervisorMQTT(ctx, os.Getenv("SUPERVISOR_TOKEN"))
	if err != nil {
		return err
	}
	accountID := topicID(config.Username)
	mqtt, err := connectPublisher(ctx, broker, accountID, dataDir+"/discovery.json")
	if err != nil {
		return err
	}
	defer mqtt.close()

	cloud := account{config: sungrow.Config{
		Username: config.Username, Password: config.Password,
		Host: config.Host, AppKey: config.AppKey,
	}}
	interval := time.Duration(config.PollInterval) * time.Second
	log.Printf("Polling current Sungrow devices every %s", interval)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		devices, err := cloud.current(ctx)
		if err == nil {
			err = mqtt.sync(ctx, devices)
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("Sungrow poll failed: %v", err)
			if err := mqtt.availability(ctx, "offline"); err != nil && ctx.Err() == nil {
				log.Printf("MQTT availability update failed: %v", err)
			}
		} else if err == nil {
			log.Printf("Published %d current Sungrow devices", len(devices))
		}
		timer := time.NewTimer(interval)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

func readOptions(path string) (options, error) {
	config := options{PollInterval: 60}
	body, err := os.ReadFile(path)
	if err != nil {
		return options{}, fmt.Errorf("read add-on options: %w", err)
	}
	if err := json.Unmarshal(body, &config); err != nil {
		return options{}, fmt.Errorf("decode add-on options: %w", err)
	}
	if config.Username == "" || config.Password == "" {
		return options{}, errors.New("set the iSolarCloud username and password in the add-on options")
	}
	if config.PollInterval < 1 || config.PollInterval > math.MaxInt64/int64(time.Second) {
		return options{}, errors.New("poll_interval must be a positive number of seconds")
	}
	return config, nil
}
