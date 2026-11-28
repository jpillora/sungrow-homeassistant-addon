# Sungrow Home Assistant Add-on

Read current plant and device data from iSolarCloud. Home Assistant MQTT discovery creates one device for each device returned by your Sungrow account. Scalar properties and current measuring points become sensors, and the **Device data** sensor carries the complete device snapshot as attributes. [Sungrow Go SDK](https://github.com/jpillora/sungrow-go-sdk)

The add-on polls current inventory and readings. It keeps one current snapshot per device on MQTT and stores discovery IDs locally so it can remove devices and properties that disappear from the account.

## Install

1. Set up Home Assistant's MQTT integration and start a broker add-on that provides the Supervisor MQTT service, such as Mosquitto broker.
2. Add this repository to the Home Assistant Add-on Store. [Add repository](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fjpillora%2Fsungrow-homeassistant-addon)
3. Install **Sungrow iSolarCloud**. Enter your iSolarCloud username and password under **Configuration**, save, and start the add-on.
4. Find the devices under **Settings → Devices & services → MQTT**. The add-on uses Home Assistant's default `homeassistant` discovery prefix.

## Configuration

| Option | Purpose |
| --- | --- |
| `username` | iSolarCloud account username |
| `password` | iSolarCloud account password |
| `poll_interval` | Seconds between polls. Defaults to 60. |
| `host` | Optional iSolarCloud gateway URL |
| `app_key` | Optional legacy application key override |

The SDK discovers a nearby gateway and supplies the legacy Android application key when the optional fields are empty. Set `host` to the gateway where your account is registered if you need a specific region.

## Build and release

```sh
go test ./...
docker build --build-arg VERSION=0.1.0 -t sungrow-homeassistant-addon .
```

The final image uses `scratch` with a static Go executable and the CA certificates used by HTTPS. A Git tag matching the version in `sungrow/config.yaml` publishes the AMD64 and ARM64 image to GitHub Container Registry. [Container package](https://github.com/users/jpillora/packages/container/package/sungrow-homeassistant-addon)

Licensed under GNU GPL version 2. [License](LICENSE)
