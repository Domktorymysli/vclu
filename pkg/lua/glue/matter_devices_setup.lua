-- Matter devices' objects and the event polling timer, once the controller is connected
if __go_matterctl_poll and MatterDevices then
	MatterDevices.setup()
	EventBus:getShared():setInterval(function()
		MatterDevices.pollEvents()
	end, 100)
end
