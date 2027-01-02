package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/camera"
	"github.com/Domktorymysli/vclu/pkg/cloud"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/history"
	"github.com/Domktorymysli/vclu/pkg/homekit"
	"github.com/Domktorymysli/vclu/pkg/logstream"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/matter"
	"github.com/Domktorymysli/vclu/pkg/mcp"
	"github.com/Domktorymysli/vclu/pkg/media"
	"github.com/Domktorymysli/vclu/pkg/metrics"
	"github.com/Domktorymysli/vclu/pkg/plugins"
	"github.com/Domktorymysli/vclu/pkg/selfupdate"
	"github.com/Domktorymysli/vclu/pkg/server"
	"github.com/Domktorymysli/vclu/pkg/stats"
	"github.com/Domktorymysli/vclu/pkg/storage"
	"github.com/Domktorymysli/vclu/pkg/updatecheck"
	"github.com/Domktorymysli/vclu/pkg/web"
)

var (
	version = "dev"
	commit  = "unknown"
)

// Compile-time guard: *server.Server is handed to the MCP layer as a LuaReloader,
// and reload/promote recover the module-load report through a type assertion to
// ModuleLoadReporter. That assertion fails silently — renaming or changing the
// signature of Server.LastModuleLoad would still compile and would quietly turn
// module-failure reporting back off. This line makes that a build error instead.
var (
	_ mcp.LuaReloader        = (*server.Server)(nil)
	_ mcp.ModuleLoadReporter = (*server.Server)(nil)
)

func main() {
	// Define flags
	var (
		listInterfaces = flag.Bool("list", false, "List available network interfaces and exit")
		iface          = flag.String("interface", "", "Network interface name (e.g., eth0, en0)")
		ip             = flag.String("ip", "", "IP address to bind to")
		dataDir        = flag.String("data-dir", "./data", "Directory for storing CLU data (runtime files, keys, etc.)")
		webPort        = flag.Int("web-port", 8080, "Web interface port")
		autoDetect     = flag.Bool("auto", false, "Auto-detect first available network interface")
		showVersion    = flag.Bool("version", false, "Show version information")
		verbose        = flag.Bool("verbose", false, "Enable verbose logging")
	)

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Virtual CLU - Grenton CLU Emulator\n\n")
		fmt.Fprintf(os.Stderr, "Usage: %s [options]\n\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Options:\n")
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExamples:\n")
		fmt.Fprintf(os.Stderr, "  %s --list                          # List available interfaces\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s --auto                          # Auto-detect interface\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s --interface eth0                # Use eth0 interface\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s --ip 192.168.1.100              # Bind to specific IP\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s --interface eth0 --data-dir /mnt/clu  # Custom data directory\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "\nDocker example:\n")
		fmt.Fprintf(os.Stderr, "  docker run -v /path/to/data:/data vclu --auto\n")
	}

	flag.Parse()

	// Handle version flag
	if *showVersion {
		fmt.Printf("Virtual CLU version %s (commit: %s)\n", version, commit)
		os.Exit(0)
	}

	// Handle list flag
	if *listInterfaces {
		if err := listNetworkInterfaces(); err != nil {
			log.Fatalf("Failed to list network interfaces: %v", err)
		}
		os.Exit(0)
	}

	// Setup logging
	if !*verbose {
		log.SetFlags(log.Ldate | log.Ltime)
	} else {
		log.SetFlags(log.Ldate | log.Ltime | log.Lshortfile)
	}

	// Print ASCII banner
	printBanner()

	// Initialize LogStream to capture logs for debug console
	logStream := logstream.NewLogStream(os.Stdout, 1000)
	log.SetOutput(logStream)

	// Determine data directory
	serverDir := *dataDir
	if serverDir == "" {
		var err error
		serverDir, err = filepath.Abs("./clu")
		if err != nil {
			log.Fatalf("Failed to get server directory: %v", err)
		}
	}

	if err := os.MkdirAll(filepath.Join(serverDir, "clu"), 0755); err != nil {
		log.Fatalf("Failed to create server directories: %v", err)
	}

	// Get local IP and network interface
	var localIP net.IP
	var macAddr net.HardwareAddr
	var err error

	switch {
	case *autoDetect:
		log.Println("Auto-detecting network interface...")
		localIP, macAddr, err = autoDetectInterface()
		if err != nil {
			log.Fatalf("Failed to auto-detect network interface: %v", err)
		}
		log.Printf("Auto-detected interface: IP=%s, MAC=%s", localIP.String(), macAddr.String())

	case *ip != "":
		localIP, macAddr, err = getNetworkInterface(*ip)
		if err != nil {
			log.Fatalf("Failed to get interface for IP %s: %v", *ip, err)
		}

	case *iface != "":
		localIP, macAddr, err = getNetworkInterface(*iface)
		if err != nil {
			log.Fatalf("Failed to get interface %s: %v", *iface, err)
		}

	default:
		fmt.Fprintf(os.Stderr, "Error: You must specify --auto, --interface, or --ip\n\n")
		flag.Usage()
		os.Exit(1)
	}

	log.Printf("Starting Virtual CLU")
	log.Printf("  Data directory: %s", serverDir)
	log.Printf("  IP Address:     %s", localIP.String())
	log.Printf("  MAC Address:    %s", macAddr.String())
	log.Printf("  Web Port:       %d", *webPort)

	// Initialize metrics collector early — must be available before Lua modules load
	cluDir := filepath.Join(serverDir, "clu")
	if mc, err := config.ReadMasterConfig(cluDir); err == nil {
		if err := logStream.SetLevel(mc.LogLevel()); err != nil {
			log.Printf("[WARN] log.level: %v; using info", err)
		}
	}
	metricsCollector := metrics.NewCollector(filepath.Join(cluDir, "metrics"),
		metrics.WithRetainDays(config.GetMetricsConfig(cluDir).RetentionDays))

	// Create CLU server
	dir := filepath.Join(serverDir, "clu")
	srv, err := server.NewServer(dir, localIP, macAddr)
	if err != nil {
		log.Fatalf("Failed to create server: %v", err)
	}

	// Wire metrics collector to Lua engine BEFORE Start() —
	// otherwise modules calling metric() during init won't register in Go
	luaEngine := srv.GetLuaEngine()
	luaEngine.SetMetricsCollector(metricsCollector)

	// Callback time limit before any module loads
	if mc, err := config.ReadMasterConfig(cluDir); err == nil {
		luaEngine.SetCallbackTimeout(mc.LuaCallbackTimeout())
	}

	// History store before Start(): user modules record changes while loading
	historyStore := history.New(historyConfig(cluDir), nil)
	historyStore.Start()
	luaEngine.SetHistoryStore(historyStore)

	// Initialize camera manager for snapshot proxy
	cameraManager := camera.NewManager()
	luaEngine.SetCameraManager(cameraManager)

	// Pictures for dashboards: "media:<name>" in Lua becomes the /media/ address (#372)
	mediaStore, err := media.Open(filepath.Join(cluDir, "media"))
	if err != nil {
		log.Printf("[MEDIA] %v; the library starts empty", err)
	}
	mediaStore.OnChange(web.GetDashboardCacheInvalidator())
	luaEngine.SetMediaResolver(mediaStore.URL)
	go mediaStore.ScaleMissing() // copies at the apps' widths of pictures uploaded before them (#441)

	if err := srv.Start(); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}

	// Get device config and keys from server
	deviceConfig, keys := srv.GetConfig()

	// Determine web directory (try multiple locations)
	webDir := findWebDir()

	// Create and start web server
	webSrv := web.NewServer(*webPort, webDir, cluDir, deviceConfig, keys, luaEngine)
	luaEngine.SetOwnTCPPorts(func() []int { return ownTCPPorts(cluDir, *webPort) })

	// Every state change (StateBus): an immediate client report, and the live dashboards read again
	luaEngine.SetClientPushHandler(func() {
		srv.NotifyClientPush()
		webSrv.NotifyStateChanged()
	})

	webSrv.SetMediaStore(mediaStore)
	webSrv.SetVersion(version)                          // Version shown in the sidebar
	plugins.SetVcluVersion(version)                     // what plugin.json's requires.vclu is checked against
	webSrv.SetCLUCommander(srv)                         // Wire up CLU commander for sending commands
	webSrv.SetBrokerController(srv)                     // Wire up MQTT broker controller
	webSrv.SetLuaReloader(srv)                          // Wire up Lua reloader for web editor
	webSrv.SetLogStream(logStream)                      // Wire up log stream for debug console
	webSrv.SetMetrics(srv.GetMetrics())                 // Wire up metrics for stats API
	webSrv.SetMQTTManager(luaEngine.GetMQTTManager())   // Wire up MQTT manager for client reconnect/test
	webSrv.SetSatelManager(luaEngine.GetSatelManager()) // Wire up Satel manager for status/scan/state (nil when disabled)

	notifications := startNotifications(cluDir, luaEngine, logStream, webSrv)

	// Initialize KV store manager for plugin persistence
	kvManager := plugins.NewKVStoreManager(cluDir)
	luaEngine.SetKVStoreManager(kvManager)

	// Start metrics collector and wire to web server
	webSrv.SetMetricsCollector(metricsCollector)
	webSrv.SetHistoryStore(historyStore)
	webSrv.SetCameraManager(cameraManager)
	metricsCollector.Start()

	// Initialize plugin loader (before callback registration so we can reload on reset)
	pluginLoader := plugins.NewLoader(cluDir)
	pluginLoader.SetLuaExecutor(luaEngine)
	webSrv.SetPluginController(pluginLoader) // Wire up plugin controller for hot loading
	// a plugin over its time limit too often goes off until the user turns it on
	luaEngine.SetOnPluginSuspend(func(id string) {
		pluginLoader.Suspend(id)
		webSrv.NotifyPluginSuspended(id)
	})
	if mc, _ := config.ReadMasterConfig(cluDir); mc != nil && mc.Plugins != nil && mc.Plugins.CallbackTimeoutMs > 0 {
		luaEngine.SetPluginTimeBudget(time.Duration(mc.Plugins.CallbackTimeoutMs)*time.Millisecond, 0)
	}

	// Set up plugins active provider for metrics
	if metrics := srv.GetMetrics(); metrics != nil {
		metrics.SetPluginsActiveFunc(func() int {
			return len(pluginLoader.GetLoadedPlugins())
		})
		// Set up HTTP request callback for plugin metrics
		luaEngine.SetHTTPRequestCallback(func(hasError bool) {
			metrics.RecordPluginHTTP(hasError)
		})
	}

	// Create the HomeKit server if enabled; it starts after the first Lua load,
	// when the exposed objects exist (see below)
	var homekitSrv *homekit.Server
	masterConfig, _ := config.ReadMasterConfig(cluDir)
	if masterConfig != nil && masterConfig.HomeKit != nil && masterConfig.HomeKit.Enabled {
		homekitSrv = homekit.NewServer(masterConfig.HomeKit, luaEngine, webSrv.GetAccessManager(), cluDir)
		// Wire up metrics for HomeKit
		homekitSrv.SetMetrics(srv.GetMetrics())
		// Wire up event-driven state notifications (StateBus → HomeKit)
		luaEngine.SetHomeKitStateHandler(homekitSrv.NotifyStateChange)
		// Set up HomeKit metrics provider functions
		if metrics := srv.GetMetrics(); metrics != nil {
			metrics.SetHomeKitFuncs(
				func() int { return len(homekitSrv.GetAccessories()) },
				func() int {
					status := homekitSrv.GetStatus()
					if status.PairingAvailable {
						return 0
					}
					return 1
				},
			)
		}
	}

	// Wire up HomeKit server to web interface
	webSrv.SetHomeKitServer(homekitSrv)

	// The Matter bridge: always made, started after the first load when turned on (panel or Matter.bridge():name)
	matterSrv := matter.New(matter.Options{Dir: cluDir, Lua: luaEngine, Access: webSrv.GetAccessManager(), Version: version})
	if am := webSrv.GetAccessManager(); am != nil {
		if n, err := matter.MigrateExcluded(cluDir, am); err != nil {
			log.Printf("[Matter] old leave-out list not moved to access: %v", err)
		} else if n > 0 {
			log.Printf("[Matter] %d objects left out of Matter are now hidden in its access", n)
		}
	}
	luaEngine.PluginIO().ReserveUDPPorts(matterSrv.Config().Port)
	luaEngine.SetMatter(lua.MatterBridge{
		Notify:  matterSrv.NotifyStateChange,
		State:   matterSrv.NotifyState,
		Enable:  matterSrv.LuaEnable,
		Reset:   matterSrv.LuaReset,
		Status:  matterSrv.LuaStatus,
		Fabrics: matterSrv.LuaFabrics,
	})
	webSrv.SetMatterServer(matterSrv)

	// The Matter controller: devices paired on the Matter devices page; their objects before the first load
	matterCtl := newMatterController(cluDir, masterConfig, srv)
	luaEngine.SetMatterController(lua.MatterControllerBridge{
		Devices: matterCtl.LuaDevices,
		Poll:    matterCtl.PollEvent,
		Command: matterCtl.Command,
	})
	webSrv.SetMatterController(matterCtl)

	// Start MCP server (always created, enabled flag gates requests at runtime)
	mcpDevices := mcp.NewDeviceProvider(luaEngine)
	mcpConfig := mcp.NewConfigProvider(cluDir)
	mcpMetrics := mcp.NewMetricsRecorder(srv.GetMetrics())
	mcpSrv := mcp.NewMCPServer(mcpDevices, webSrv.GetAccessManager(), mcpConfig, mcpMetrics)
	mcpSrv.SetFileProvider(mcp.NewFileProvider(cluDir))
	mcpSrv.SetLogProvider(logStream)
	mcpSrv.SetLuaExecutor(luaEngine)
	mcpSrv.SetMetricsCollector(metricsCollector)
	mcpSrv.SetHistoryStore(historyStore)
	mcpSrv.SetMediaStore(mediaStore)

	mcpSrv.SetBroker(srv.GetMQTTBroker())
	mcpSrv.SetMQTTCredentialProvider(luaEngine.GetMQTTManager())

	// Initialize workspace and sandbox for MCP Layer 2 draft pipeline
	mcpSrv.InitWorkspace(cluDir, luaEngine.GetRuntimePath(), srv)
	// srv is passed as an mcp.LuaReloader; reload/promote additionally type-assert
	// it to mcp.ModuleLoadReporter to report modules that failed to load. That
	// assertion is soft — the compile-time guard at the top of this file fails the
	// build if the method is renamed, instead of silently disabling the reporting.

	if masterConfig != nil && masterConfig.MCP != nil && masterConfig.MCP.Enabled {
		mcpSrv.SetEnabled(true)
	}
	mcpSrv.SetMatter(matterSrv)
	mcpSrv.SetMatterController(matterCtl)
	webSrv.SetMCPServer(mcpSrv)

	// Register pre-reset callback to block HomeKit callbacks BEFORE Lua reload
	// Made below, before the first load; a reload tells it which dashboards are remote.
	var cloudClient *cloud.Client
	// Started after the first load, when the exposed devices exist.
	var automations *automation.Engine
	// automationsRef is automations for other goroutines (the cloud's), set once it started.
	var automationsRef atomic.Pointer[automation.Engine]

	srv.SetOnLuaPreReset(func() {
		if homekitSrv != nil {
			homekitSrv.SetInitializing(true)
		}
		// the device list from a half-loaded Lua must not reach the cloud
		if cloudClient != nil {
			cloudClient.ObjectsHold()
		}
	})

	// Register pre-load callback: access sync + plugins (runs BEFORE user.lua on every load/reload)
	accessSyncFunc := webSrv.GetAccessSyncFunc()
	syncConfigFunc := webSrv.GetSyncConfigSyncFunc()
	srv.SetOnPreLuaLoad(func() {
		if accessSyncFunc != nil {
			accessSyncFunc()
		}
		if syncConfigFunc != nil {
			syncConfigFunc()
		}
		if err := pluginLoader.LoadAllEnabled(); err != nil {
			log.Printf("Warning: Some plugins failed to load: %v", err)
		}
		pluginsLoaded(webSrv, pluginLoader) // a plugin updated on load has no notice left
	})

	// Register post-load callback: auto-expose + HomeKit (runs AFTER user.lua + plugins)
	srv.SetOnLuaReset(func() {
		// Auto-expose remaining registry objects (respects AccessControl + manual expose)
		if _, err := luaEngine.Execute("exposeRegistry()"); err != nil {
			log.Printf("   ⚠️  Failed to auto-expose registry: %v", err)
		}
		// links from plugins' wizards, now that the house's objects and their access are known
		if _, err := luaEngine.Execute("PluginBindings:start()"); err != nil {
			log.Printf("   ⚠️  Plugin links not applied: %v", err)
		}
		// Open dashboards fetch their definition again
		webSrv.DashboardsReloaded()
		// Rebuild the bridge if the exposed objects changed, then let Home app
		// writes through again once the state has settled
		if homekitSrv != nil {
			gen := homekitSrv.InitGen() // this reload's pause, taken before Sync can wait
			go func() {
				if err := homekitSrv.Sync(); err != nil {
					log.Printf("[HomeKit] bridge not updated after Lua reload: %v", err)
				}
				homekitSrv.ResumeGen(gen, 3*time.Second)
			}()
		}
		// the load is complete: Matter.bridge():name() from code takes effect now, never mid-load
		go func() {
			if err := matterSrv.Loaded(); err != nil {
				log.Printf("[Matter] bridge not updated after Lua reload: %v", err)
			}
		}()
		if cloudClient != nil {
			go cloudClient.DashboardsChanged()
			go cloudClient.AppActionsChanged()
			cloudClient.ObjectsRelease() // after exposeRegistry: the whole list, once
		}
		if automations != nil {
			go automations.Refresh() // reads the devices again: not from the Lua loop
		}
	})

	// where Notify's notifications go: before Lua loads plugins and modules
	startNotifyRoutes(cluDir, luaEngine, webSrv, mcpSrv)

	// The vCLU app at home connects here on the LAN with a token issued through the cloud.
	localAccess := startLocalAccess(webSrv, cluDir, masterConfig)

	// vclu cloud: connects only once paired in the panel (/cloud). Made before Lua loads, so
	// Cloud.notify works from the first script; notifications wait for the connection.
	cloudClient = cloud.New(cloud.Options{
		Dir:          cluDir,
		Name:         deviceName(masterConfig),
		Version:      version,
		Platform:     runtime.GOOS + "/" + runtime.GOARCH,
		Health:       cloudSeen(localAccess, cloudHealth(time.Now(), luaEngine.GetMQTTManager(), luaEngine.GetSatelManager(), homekitSrv)),
		NotifyAction: cloudNotifyAction(luaEngine),
		Presence:     cloudPresence(luaEngine),
		Tunnel:       webSrv.TunnelHandler(),
		Dashboards:   cloudDashboards(luaEngine),
		Members:      automationMembers(cloudMembers(localAccess), automationsRef.Load),
		Forgotten:    automationForgotten(cloudForgotten(localAccess), automationsRef.Load),
		Objects:      cloudObjects(luaEngine, automationsLevel(webSrv.GetAccessManager())),
		Command:      cloudCommand(luaEngine, localAccess.NoteApp),
		States:       cloudStates(luaEngine),
		AppActions:   cloudAppActions(luaEngine, pluginLoader.PluginName),
		AppAction:    cloudAppAction(luaEngine, localAccess.NoteApp),
		Metrics:      metricsCollector,
		Automations:  func() bool { e := automationsRef.Load(); return e != nil && e.On() },
	})
	webSrv.GetAccessManager().OnSave(cloudClient.ObjectsChanged) // the Automations column goes with the devices
	bridge := cloudBridge(cloudClient)
	bridge.PINLocked = notifications.pinLocked
	luaEngine.SetCloud(bridge)

	// Load CLU data (plugins → user.lua → om.lua → MQTT → expose)
	srv.LoadInitialData()

	automationsStop := make(chan struct{})
	var roles func(string) ([]string, bool, bool) // without local access no list is kept: members' automations reach nothing
	if localAccess != nil {
		roles = localAccess.MemberRoles
	}
	automations = startAutomations(cluDir, luaEngine, webSrv.GetAccessManager(), roles, historyStore, automationsStop)
	if automations != nil {
		automationsRef.Store(automations)
		webSrv.OnAccessChange(automations.AccessChanged)
		mcpSrv.SetAutomations(automations)
		webSrv.SetAutomations(automations)
		webSrv.SetAutomationViewer(automationViewer(luaEngine, roles))
		webSrv.SetAutomationLevel(lua.AutomationAccess{Engine: luaEngine, Members: roles}.MemberLevel)
	}

	// HomeKit after the first load: started earlier it published an empty bridge
	if homekitSrv != nil {
		if err := homekitSrv.Start(); err != nil {
			log.Printf("Warning: Failed to start HomeKit server: %v", err)
		} else {
			log.Printf("HomeKit bridge started on port %d", masterConfig.HomeKit.Port)
		}
	}

	// after the first load: Matter.bridge():name() in code, the panel's switch, then the objects
	if err := matterSrv.Loaded(); err != nil {
		log.Printf("Warning: Matter bridge not started: %v", err)
	}

	// New-version check; the setting is read before every check, so the switch needs no restart
	updateChecker := updatecheck.New(updatecheck.Options{
		Dir:      cluDir,
		Version:  version,
		Enabled:  func() bool { return config.UpdateCheckEnabled(cluDir) },
		OnAnswer: webSrv.UpdateAnswered, // then the plugins, from the same check
	})
	webSrv.SetUpdateChecker(updateChecker)
	webSrv.SetSelfUpdater(selfupdate.New(selfupdate.Options{DataDir: serverDir, Version: version}))

	// Disk space: walked off the Lua loop; nearly full makes history keep 7 days
	storageMonitor := storage.New(storage.Options{
		DataDir:         serverDir,
		UpdateBackups:   storage.UpdateBackupsGlob(),
		HistoryLast24h:  historyStore.WrittenLast24h,
		LogBytesPerHour: logStream.BytesLastHour,
		OnLevel:         func(l storage.Level) { historyStore.SetDiskLow(l == storage.LevelCritical) },
		Metrics:         metricsCollector,
	})
	webSrv.SetStorageMonitor(storageMonitor)
	go storageMonitor.Run(context.Background())
	go metricsCollector.RunRuntime(context.Background())
	go metricsCollector.RunMatter(context.Background(), func() stats.MatterSnapshot { return matterSrv.Status().Snapshot() })

	if err := webSrv.Start(); err != nil {
		log.Fatalf("Failed to start web server: %v", err)
	}

	updateCtx, stopUpdateCheck := context.WithCancel(context.Background())
	go updateChecker.Run(updateCtx)
	go markStarted(updateCtx, *webPort, webSrv) // modules are loaded: the updater's start check
	webSrv.SetCloudClient(cloudClient)
	cloudClient.Start()

	// Wait for interrupt signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	log.Println("Virtual CLU is running. Press Ctrl+C to stop.")
	<-sigChan

	log.Println("Shutting down...")
	stopUpdateCheck()
	close(automationsStop)
	// bye first: the cloud then waits longer before alerting the owner
	cloudClient.Shutdown("shutdown", 2*time.Minute)
	go historyStore.Flush() // early write in case a slow stop below runs into the systemd kill; Close bounds the wait
	metricsCollector.Stop() // final flush before exit
	// Matter before HomeKit: its CloseSession lets the controllers reconnect at once after the restart
	matterCtl.Stop()
	matterSrv.Stop()
	if homekitSrv != nil {
		if err := homekitSrv.Stop(); err != nil {
			log.Printf("Error stopping HomeKit server: %v", err)
		}
	}
	if err := webSrv.Stop(); err != nil {
		log.Printf("Error stopping web server: %v", err)
	}
	notifications.Close()
	if err := srv.Stop(); err != nil {
		log.Printf("Error stopping server: %v", err)
	}
	// after every producer (Lua, web, MCP, HomeKit) has stopped
	if err := historyStore.Close(10 * time.Second); err != nil {
		log.Printf("Error writing history: %v", err)
	}
}

// markStarted waits for the web server to answer, then tells an update from the panel that
// this version started.
func markStarted(ctx context.Context, port int, webSrv *web.Server) {
	client := &http.Client{Timeout: 2 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d/api/health", port)
	for range 60 {
		if resp, err := client.Get(url); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				webSrv.UpdateStarted(ctx)
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	log.Printf("[Update] the web server did not answer on port %d; start not marked", port)
}

// fileExists checks if a file or directory exists
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// findWebDir finds the web directory by checking multiple locations
func findWebDir() string {
	// Get executable path
	execPath, err := os.Executable()
	if err == nil {
		execDir := filepath.Dir(execPath)
		// Try web directory next to binary (e.g., /opt/vclu/web)
		webDir := filepath.Join(execDir, "web")
		if fileExists(filepath.Join(webDir, "templates")) {
			log.Printf("Found web directory at: %s", webDir)
			return webDir
		}
	}

	// Try relative to working directory
	if fileExists(filepath.Join("./web", "templates")) {
		log.Printf("Found web directory at: ./web")
		return "./web"
	}

	// Try relative to project root (development)
	if fileExists(filepath.Join("../../web", "templates")) {
		log.Printf("Found web directory at: ../../web")
		return "../../web"
	}

	// Fallback - will fail later if web dir is needed
	log.Printf("Warning: Web directory not found, web interface may not work")
	return "./web"
}

// getNetworkInterface gets the local IP and MAC address from interface name or IP
func getNetworkInterface(nameOrIP string) (net.IP, net.HardwareAddr, error) {
	// Try to parse as IP address first
	ip := net.ParseIP(nameOrIP)
	if ip != nil {
		// Find interface with this IP
		ifaces, err := net.Interfaces()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to list interfaces: %w", err)
		}

		for _, iface := range ifaces {
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}

			for _, addr := range addrs {
				var ifaceIP net.IP
				switch v := addr.(type) {
				case *net.IPNet:
					ifaceIP = v.IP
				case *net.IPAddr:
					ifaceIP = v.IP
				}

				if ifaceIP != nil && ifaceIP.Equal(ip) {
					return ip, iface.HardwareAddr, nil
				}
			}
		}

		return nil, nil, fmt.Errorf("no interface found with IP: %s", nameOrIP)
	}

	// Try as interface name
	iface, err := net.InterfaceByName(nameOrIP)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get interface %s: %w", nameOrIP, err)
	}

	addrs, err := iface.Addrs()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get addresses for interface %s: %w", nameOrIP, err)
	}

	// Find first IPv4 address
	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}

		// Check if it's IPv4
		if ip != nil && ip.To4() != nil {
			return ip, iface.HardwareAddr, nil
		}
	}

	return nil, nil, fmt.Errorf("no IPv4 address found for interface %s", nameOrIP)
}

// autoDetectInterface automatically detects the first available network interface
func autoDetectInterface() (net.IP, net.HardwareAddr, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list interfaces: %w", err)
	}

	for _, iface := range ifaces {
		// Skip loopback and down interfaces
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		// Find first IPv4 address
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}

			// Return first IPv4 address found
			if ip != nil && ip.To4() != nil {
				return ip, iface.HardwareAddr, nil
			}
		}
	}

	return nil, nil, fmt.Errorf("no suitable network interface found")
}

// listNetworkInterfaces lists all available network interfaces with IPv4 addresses
func listNetworkInterfaces() error {
	ifaces, err := net.Interfaces()
	if err != nil {
		return fmt.Errorf("failed to list interfaces: %w", err)
	}

	fmt.Println("Available network interfaces:")
	fmt.Println("========================================")

	foundAny := false
	for _, iface := range ifaces {
		// Skip loopback and down interfaces
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		// Find IPv4 addresses
		var ipv4Addrs []string
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}

			// Only show IPv4 addresses
			if ip != nil && ip.To4() != nil {
				ipv4Addrs = append(ipv4Addrs, ip.String())
			}
		}

		// Only show interfaces with IPv4 addresses
		if len(ipv4Addrs) > 0 {
			foundAny = true
			fmt.Printf("\nInterface: %s\n", iface.Name)
			fmt.Printf("  MAC:     %s\n", iface.HardwareAddr.String())
			for _, ip := range ipv4Addrs {
				fmt.Printf("  IPv4:    %s\n", ip)
			}
		}
	}

	if !foundAny {
		fmt.Println("\nNo suitable network interfaces found (need UP interface with IPv4)")
	}

	fmt.Println("\n========================================")
	fmt.Printf("Usage: %s <interface-name-or-ip>\n", os.Args[0])

	return nil
}

// printBanner prints the ASCII art banner
func printBanner() {
	banner := `
    ██╗   ██╗ ██████╗██╗     ██╗   ██╗
    ██║   ██║██╔════╝██║     ██║   ██║
    ██║   ██║██║     ██║     ██║   ██║
    ╚██╗ ██╔╝██║     ██║     ██║   ██║
     ╚████╔╝ ╚██████╗███████╗╚██████╔╝
      ╚═══╝   ╚═════╝╚══════╝ ╚═════╝  v%s
    ───────────────────────────────────
    vCLU by Tytus
    ───────────────────────────────────
`
	fmt.Printf(banner, version)
}

// historyConfig falls back to defaults when .vclu.json cannot be read.
func historyConfig(cluDir string) history.Config {
	cfg, err := history.LoadConfig(cluDir)
	if err != nil {
		log.Printf("History settings: %v (using defaults)", err)
	}
	return cfg
}

// ownTCPPorts: where vclu listens (panel, MQTT broker and its WebSocket, HomeKit); a
// plugin's HTTP does not reach these on this machine.
func ownTCPPorts(cluDir string, webPort int) []int {
	ports := []int{webPort}
	if b := config.GetMQTTBrokerConfig(cluDir); b != nil && b.Enabled {
		ports = append(ports, cmp.Or(b.Port, 1883))
		if b.WSPort > 0 {
			ports = append(ports, b.WSPort)
		}
	}
	mc, _ := config.ReadMasterConfig(cluDir)
	if mc != nil && mc.HomeKit != nil && mc.HomeKit.Enabled {
		ports = append(ports, cmp.Or(mc.HomeKit.Port, 5123))
	}
	var cc *config.VCLUCloudConfig // the app's LAN listener (startLocalAccess)
	if mc != nil {
		cc = mc.Cloud
	}
	if p := cc.LocalListenPort(); p > 0 {
		ports = append(ports, p)
	}
	return ports
}
