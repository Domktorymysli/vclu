-- Z-Wave event polling, once the manager is set
if __go_zwave_poll_event and ZWave then
	EventBus:getShared():setInterval(function()
		ZWave.pollEvents()
	end, 100)
end
