### Integrations

- **Home Assistant keeps working after a project is sent from Object Manager** - the reset that follows a send now builds Lua the same way as a reload: commands from HA and states to HA work again without restarting vclu. With the built-in broker HA also comes back after any reload, and the default MQTT access from the settings holds after a reload too ([#380](https://github.com/Domktorymysli/vclu/issues/380)).
