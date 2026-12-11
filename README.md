# Sungrow Home Assistant Add-on

Read Sungrow inverter telemetry over local encrypted Modbus or poll plant and device data from iSolarCloud. Home Assistant MQTT discovery creates a device for each inverter or cloud device the add-on polls. Scalar properties and measuring points become sensors, and the **Device data** sensor carries the complete device snapshot as attributes. [Sungrow Go SDK](https://github.com/jpillora/sungrow-go-sdk)

The add-on polls current inventory and readings. It keeps one current snapshot per device on MQTT and stores discovery IDs locally so it can remove devices and properties that disappear from the account.

## Install

1. Start a broker add-on that provides the Supervisor MQTT service, such as Mosquitto broker. Enable discovery in the Home Assistant MQTT integration with the default `homeassistant` prefix.
2. Add this repository to the Home Assistant Add-on Store. [Add repository](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fjpillora%2Fsungrow-homeassistant-addon)
3. Install **Sungrow iSolarCloud**. Set the local address or your iSolarCloud username and password under **Configuration**, save, and start the add-on.
4. Find the devices under **Settings → Devices & services → MQTT**.

## Configuration

| Option | Purpose |
| --- | --- |
| `username` | iSolarCloud account username |
| `password` | iSolarCloud account password |
| `poll_interval` | Seconds between polls. Defaults to 60. |
| `host` | Optional iSolarCloud gateway URL |
| `app_key` | Optional legacy application key override |
| `local_address` | Optional dongle hostname or IP, for example `192.168.1.50`. Enables local Modbus polling on port 502 by default. Use `host:port` to select another port. |
| `local_unit_id` | Optional Modbus unit ID. Defaults to 1. |

The SDK discovers a nearby gateway and supplies the legacy Android application key when the optional fields are empty. Set `host` to the gateway where your account is registered if you need a specific region.

With `local_address` set, the add-on reads total active power (W) and today's yield (kWh) from one string inverter without iSolarCloud credentials. Local mode was verified on an SG8K-D with a WiFi V31 dongle. Switching to local mode replaces this add-on's MQTT cloud devices with a local inverter device. Update any dashboard cards and automations that refer to the previous entities.

## Build and release

```sh
go test ./...
docker build --build-arg VERSION=0.2.1 -t sungrow-homeassistant-addon .
```

The final image uses `scratch` with a static Go executable and the CA certificates used by HTTPS. A Git tag matching the version in `sungrow/config.yaml` publishes the AMD64 and ARM64 image to GitHub Container Registry. [Container package](https://github.com/users/jpillora/packages/container/package/sungrow-homeassistant-addon)

Licensed under GNU GPL version 2. [License](LICENSE)
