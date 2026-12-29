# Changelog

## v1.17.0 (2026-12-29)

### English

**Highlights:** Matter devices of other brands in vclu; one way to send notifications, with a Powiadomienia page and channels from plugins; dashboards for the car screen.

**Before you update**
- A dashboard with `:remote({ pin = true })` needs its `:pin("1234")`, or the module stops loading ([#517](https://github.com/Domktorymysli/vclu/issues/517)).
- `:pin()` without `:auth()` now asks for the PIN in the panel too; add `:auth('public')` to keep the panel open ([#517](https://github.com/Domktorymysli/vclu/issues/517)).
- A `link` tile opens only `http(s)://`, `tel:`, `mailto:` or a panel page; another address stops the module ([#505](https://github.com/Domktorymysli/vclu/pull/505)).
- An AI agent promotes a module only after its test passed, or asks you first ([#432](https://github.com/Domktorymysli/vclu/issues/432)).

**New**
- Matter devices: pair a Shelly plug or another Matter device with its sticker code and use it as a vclu object ([#470](https://github.com/Domktorymysli/vclu/pull/470)).
- Notifications: modules say what happened, routes say where it goes: the app, Telegram, your own channel ([#363](https://github.com/Domktorymysli/vclu/issues/363)).
- Powiadomienia page: who sends where, mute a sender, test a channel ([#363](https://github.com/Domktorymysli/vclu/issues/363)).
- Car dashboards: up to 6 big buttons for the apps' car screen, optionally behind a PIN kept on the phone; CarPlay comes in the next iPhone app ([#468](https://github.com/Domktorymysli/vclu/issues/468)).
- `:remote({ lan = true })`: a dashboard in the app only on the home network, never through the cloud ([#473](https://github.com/Domktorymysli/vclu/issues/473)).
- `:theme()` takes a function: the dashboard's look follows the home, day and night ([#512](https://github.com/Domktorymysli/vclu/issues/512)).
- Lists: tap an item to edit it in place (`onEdit`) ([#487](https://github.com/Domktorymysli/vclu/issues/487)).
- Plugins: their own widgets on their own dashboard, working right after install ([#481](https://github.com/Domktorymysli/vclu/issues/481)).
- Plugin wizard: select all devices at once. Thanks @VonXavier ([#360](https://github.com/Domktorymysli/vclu/issues/360)).
- AI agents: draft tests are 3-4× faster and see the CLU's last values ([#431](https://github.com/Domktorymysli/vclu/issues/431), [#474](https://github.com/Domktorymysli/vclu/issues/474)).

**Fixes**
- A thermostat no longer switches off when the temperature stays the same for 15 minutes ([#490](https://github.com/Domktorymysli/vclu/issues/490)).
- MQTT subscriptions made at start are no longer lost after a restart ([#491](https://github.com/Domktorymysli/vclu/issues/491)).
- `:maxOn` notifications name the device and come once per incident ([#460](https://github.com/Domktorymysli/vclu/issues/460)).
- A thermostat or light changed right after a Matter command no longer jumps back in Apple Home ([#503](https://github.com/Domktorymysli/vclu/issues/503)).
- Smaller fixes: a help link on every panel page, myGrenton import keeps widgets without an action, buttons in the admins' push work ([#515](https://github.com/Domktorymysli/vclu/pull/515), [#506](https://github.com/Domktorymysli/vclu/pull/506), [#518](https://github.com/Domktorymysli/vclu/issues/518)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.16.1...v1.17.0

### Po polsku

**Najważniejsze:** urządzenia Matter innych marek w vclu; jeden sposób wysyłania powiadomień, ze stroną Powiadomienia i kanałami z pluginów; dashboardy na ekran samochodu.

**Przed aktualizacją**
- Dashboard z `:remote({ pin = true })` musi mieć `:pin("1234")`, inaczej moduł się nie załaduje ([#517](https://github.com/Domktorymysli/vclu/issues/517)).
- `:pin()` bez `:auth()` pyta teraz o PIN także w panelu; dopisz `:auth('public')`, jeśli panel ma zostać otwarty ([#517](https://github.com/Domktorymysli/vclu/issues/517)).
- Kafel `link` otwiera tylko `http(s)://`, `tel:`, `mailto:` albo stronę panelu; inny adres zatrzymuje moduł ([#505](https://github.com/Domktorymysli/vclu/pull/505)).
- Agent AI wgrywa moduł dopiero po udanym teście albo najpierw pyta Ciebie ([#432](https://github.com/Domktorymysli/vclu/issues/432)).

**Nowe**
- Urządzenia Matter: sparuj gniazdko Shelly albo inne urządzenie Matter kodem z naklejki i używaj go jak obiektu vclu ([#470](https://github.com/Domktorymysli/vclu/pull/470)).
- Powiadomienia: moduł mówi, co się stało, a trasa, dokąd to idzie: aplikacja, Telegram, własny kanał ([#363](https://github.com/Domktorymysli/vclu/issues/363)).
- Strona Powiadomienia: kto wysyła dokąd, wyciszanie nadawcy, test kanału ([#363](https://github.com/Domktorymysli/vclu/issues/363)).
- Dashboardy do samochodu: do 6 dużych przycisków na ekran auta, także z PIN-em trzymanym w telefonie; CarPlay w kolejnej wersji aplikacji na iPhone'a ([#468](https://github.com/Domktorymysli/vclu/issues/468)).
- `:remote({ lan = true })`: dashboard w aplikacji tylko w sieci domowej, nigdy przez chmurę ([#473](https://github.com/Domktorymysli/vclu/issues/473)).
- `:theme()` przyjmuje funkcję: wygląd dashboardu idzie za domem, w dzień i w nocy ([#512](https://github.com/Domktorymysli/vclu/issues/512)).
- Listy: stuknij pozycję, żeby ją poprawić w miejscu (`onEdit`) ([#487](https://github.com/Domktorymysli/vclu/issues/487)).
- Pluginy: własne widgety na własnym dashboardzie, działają zaraz po instalacji ([#481](https://github.com/Domktorymysli/vclu/issues/481)).
- Kreator pluginu: zaznacz wszystkie urządzenia naraz. Dzięki @VonXavier ([#360](https://github.com/Domktorymysli/vclu/issues/360)).
- Agenci AI: testy szkiców 3-4× szybsze i z ostatnimi wartościami z CLU ([#431](https://github.com/Domktorymysli/vclu/issues/431), [#474](https://github.com/Domktorymysli/vclu/issues/474)).

**Poprawki**
- Termostat nie wyłącza się, gdy temperatura przez 15 minut stoi w miejscu ([#490](https://github.com/Domktorymysli/vclu/issues/490)).
- Subskrypcje MQTT robione przy starcie nie giną po restarcie ([#491](https://github.com/Domktorymysli/vclu/issues/491)).
- Powiadomienia `:maxOn` podają nazwę urządzenia i przychodzą raz na zdarzenie ([#460](https://github.com/Domktorymysli/vclu/issues/460)).
- Termostat albo światło zmienione zaraz po komendzie z Matter nie wraca już do starego stanu w Apple Home ([#503](https://github.com/Domktorymysli/vclu/issues/503)).
- Drobne poprawki: link do pomocy na każdej stronie panelu, import myGrenton zachowuje widgety bez akcji, działają przyciski w pushu dla adminów ([#515](https://github.com/Domktorymysli/vclu/pull/515), [#506](https://github.com/Domktorymysli/vclu/pull/506), [#518](https://github.com/Domktorymysli/vclu/issues/518)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.16.1...v1.17.0

## v1.16.1 (2026-12-23)

### English

**Highlights:** Z-Wave devices and presence sensors of a CLU Z-Wave are imported; logs keep hours instead of minutes; analog inputs show their voltage.

**Before you update**
- Analog inputs (`ANA…`) and a module's supply voltage (`POW…`) become voltage sensors: in Home Assistant `binary_sensor.…` becomes `sensor.…`, update automations that use it ([#463](https://github.com/Domktorymysli/vclu/issues/463)).
- Debug lines are no longer kept all the time: on the Debug page "Show debug" keeps them for 15 minutes ([#463](https://github.com/Domktorymysli/vclu/issues/463)).
- To get the new Z-Wave devices and presence sensors, import the OM project again and add them on Grenton → Sync ([#440](https://github.com/Domktorymysli/vclu/issues/440)).

**New**
- Z-Wave devices behind a CLU Z-Wave are imported with their types: switches, dimmers, rollers, sensors ([#448](https://github.com/Domktorymysli/vclu/pull/448)).
- Presence sensors of a CLU Z-Wave, read only, as occupancy in Home Assistant and Apple Home ([#477](https://github.com/Domktorymysli/vclu/pull/477)).
- The OM import lists the objects vclu leaves out, instead of dropping them silently ([#477](https://github.com/Domktorymysli/vclu/pull/477)).
- myGrenton's two-value tile (e.g. temperature and humidity) is imported to dashboards ([#484](https://github.com/Domktorymysli/vclu/issues/484)).

**Fixes**
- The log page keeps hours of info and warnings; debug no longer pushes them out ([#463](https://github.com/Domktorymysli/vclu/issues/463)).
- Virtual I/O modules use the object ids from the Object Manager project ([#462](https://github.com/Domktorymysli/vclu/issues/462)).
- Security: the access check of remote dashboards and the panel's MCP page asking for the login ([#479](https://github.com/Domktorymysli/vclu/pull/479), [#486](https://github.com/Domktorymysli/vclu/pull/486)).
- The bottom of the panel's pages is no longer cut off on a phone ([#480](https://github.com/Domktorymysli/vclu/pull/480)).
- Smaller fixes: draft tests see the house's calendars; a calendar event the cloud cannot add is reported instead of failing; an agent's request for debug logs starts collecting them ([#464](https://github.com/Domktorymysli/vclu/issues/464)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.16.0...v1.16.1

### Po polsku

**Najważniejsze:** import urządzeń Z-Wave i czujników obecności z CLU Z-Wave; logi z kilku godzin zamiast minut; wejścia analogowe pokazują napięcie.

**Przed aktualizacją**
- Wejścia analogowe (`ANA…`) i napięcie zasilania modułu (`POW…`) stają się czujnikami napięcia: w Home Assistancie `binary_sensor.…` zmienia się w `sensor.…`, popraw automatyzacje, które go używają ([#463](https://github.com/Domktorymysli/vclu/issues/463)).
- Linie debug nie są już zbierane stale: na stronie Debug „Pokaż debug” zbiera je przez 15 minut ([#463](https://github.com/Domktorymysli/vclu/issues/463)).
- Żeby dostać nowe urządzenia Z-Wave i czujniki obecności, zaimportuj ponownie projekt OM i dodaj je w Grenton → Sync ([#440](https://github.com/Domktorymysli/vclu/issues/440)).

**Nowe**
- Urządzenia Z-Wave za CLU Z-Wave importują się z typami: przełączniki, ściemniacze, rolety, czujniki ([#448](https://github.com/Domktorymysli/vclu/pull/448)).
- Czujniki obecności z CLU Z-Wave, tylko do odczytu, jako obecność w Home Assistancie i Apple Home ([#477](https://github.com/Domktorymysli/vclu/pull/477)).
- Import OM wymienia obiekty, które vclu pomija, zamiast gubić je po cichu ([#477](https://github.com/Domktorymysli/vclu/pull/477)).
- Kafel myGrenton z dwiema wartościami (np. temperatura i wilgotność) trafia na dashboardy ([#484](https://github.com/Domktorymysli/vclu/issues/484)).

**Poprawki**
- Strona logów trzyma informacje i ostrzeżenia z kilku godzin; debug ich już nie wypycha ([#463](https://github.com/Domktorymysli/vclu/issues/463)).
- Wirtualne moduły wejść/wyjść mają numery obiektów z projektu Object Managera ([#462](https://github.com/Domktorymysli/vclu/issues/462)).
- Bezpieczeństwo: sprawdzanie dostępu do zdalnych dashboardów i logowanie na stronie MCP w panelu ([#479](https://github.com/Domktorymysli/vclu/pull/479), [#486](https://github.com/Domktorymysli/vclu/pull/486)).
- Dół stron panelu nie jest już ucięty na telefonie ([#480](https://github.com/Domktorymysli/vclu/pull/480)).
- Drobne poprawki: test szkicu widzi kalendarze domu; wydarzenie, którego chmura nie doda, jest zgłaszane zamiast błędu; prośba agenta o logi debug zaczyna je zbierać ([#464](https://github.com/Domktorymysli/vclu/issues/464)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.16.0...v1.16.1

## v1.16.0 (2026-12-19)

### English

**Highlights:** a Matter bridge built into vclu for Apple Home, Google Home, Alexa and Home Assistant; safer outputs; Grenton event schedulers; pictures in the phone apps and a view of what each person sees.

**Before you update**
- A device with a PIN or a confirmation (a gate, a door release) is read-only in Apple Home and Matter: it shows its state, but you switch it from a dashboard or the app ([#458](https://github.com/Domktorymysli/vclu/pull/458)).
- HomeKit shows "No Response" instead of off while a CLU does not answer, and right after a restart until the CLU reports ([#418](https://github.com/Domktorymysli/vclu/issues/418)).
- A command left retained on the MQTT broker is no longer run; clear it with `mosquitto_pub -r -n -t <topic>` ([#416](https://github.com/Domktorymysli/vclu/issues/416)).

**New**
- Matter bridge in vclu itself, no extra server: lights, colour lights, covers with slats, heating and cooling thermostats, fans, scenes and temperature, light, contact and motion sensors in Apple Home, Google Home, Alexa and Home Assistant. Off by default; turn it on on the Matter page, each pairing gets a new code. Built on [vclu-loom](https://github.com/Domktorymysli/vclu-loom) ([#428](https://github.com/Domktorymysli/vclu/issues/428)).
- What each person sees: on the Access page pick a role and see the devices and dashboards it gets in the app, what is left out and what to change ([#442](https://github.com/Domktorymysli/vclu/issues/442)).
- Grenton event schedulers: read and change their rules in modules and on a new dashboard tile; a myGrenton dashboard brings the tile along ([#438](https://github.com/Domktorymysli/vclu/issues/438)).
- Pictures in the phone apps: library pictures on dashboards shared through the cloud show in the apps, in a size that fits the phone ([#441](https://github.com/Domktorymysli/vclu/issues/441)).
- Wall tablet layouts: sections side by side with `section:part('half')` and the header in a side column ([#401](https://github.com/Domktorymysli/vclu/issues/401)).
- The HomeKit and MQTT pages set access per object in the same table as the Access page; HomeKit changes apply without a restart ([#443](https://github.com/Domktorymysli/vclu/issues/443)).

**Safety**
- `expose():maxOn(seconds)` switches an output off after a set time on, whoever switched it on, a wall button too; a failed off is retried and sent as a notification ([#417](https://github.com/Domktorymysli/vclu/issues/417)).
- Unknown is not off: a device without a reading, or behind a CLU that does not answer, shows as unavailable in HomeKit, Home Assistant, Matter and on dashboards ([#418](https://github.com/Domktorymysli/vclu/issues/418)).
- A late or repeated action is refused: a phone resending a gate pulse after vclu restarted no longer pulses it twice ([#419](https://github.com/Domktorymysli/vclu/issues/419)).

**Fixes**
- A house with many objects starts and reloads faster, seconds faster with a thousand or more ([#457](https://github.com/Domktorymysli/vclu/pull/457)).
- A tile's error starts with the reason and the line, so a narrow tile no longer cuts them off ([#450](https://github.com/Domktorymysli/vclu/pull/450)).
- Smaller fixes: without a time zone set (a bare Docker image) the calendar and event schedulers no longer show the wrong day near midnight; an event scheduler reads its rules again after hitting the timer limit; the Statistics page has a Matter card.

**For agents (MCP)**
- Draft tests behave like the house: dashboards with drawings and pictures pass, Modbus and Satel calls are listed, and a busy house no longer holds the test up ([#455](https://github.com/Domktorymysli/vclu/pull/455), [#457](https://github.com/Domktorymysli/vclu/pull/457)).
- Agents are told which names vclu reserves (such as `_`), so a dashboard loop no longer breaks every tile ([#451](https://github.com/Domktorymysli/vclu/pull/451)).
- Device answers say whether a device is reachable and when it last reported; `vclu_matter` gives the bridge's status ([#418](https://github.com/Domktorymysli/vclu/issues/418)).

**Plugins**
- A plugin's WebSocket reaches a service on the vclu machine on a port the plugin lists ([#338](https://github.com/Domktorymysli/vclu/issues/338)).
- A plugin can tell a retained MQTT command from a fresh one ([#416](https://github.com/Domktorymysli/vclu/issues/416)).
- A plugin cannot change limits you set on its devices, such as `:maxOn` ([#454](https://github.com/Domktorymysli/vclu/pull/454)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.15.2...v1.16.0

### Po polsku

**Najważniejsze:** most Matter wbudowany w vclu dla Apple Home, Google Home, Alexy i Home Assistanta; bezpieczniejsze wyjścia; harmonogramy zdarzeń Grentona; obrazki w aplikacjach na telefon i podgląd, co widzi każda osoba.

**Przed aktualizacją**
- Urządzenie z PIN-em albo potwierdzeniem (brama, elektrozaczep) jest w Apple Home i Matter tylko do odczytu: widać jego stan, a przełączasz je z dashboardu albo aplikacji ([#458](https://github.com/Domktorymysli/vclu/pull/458)).
- HomeKit pokazuje „Brak odpowiedzi” zamiast „wyłączone”, gdy CLU nie odpowiada, oraz zaraz po restarcie, dopóki CLU się nie zgłosi ([#418](https://github.com/Domktorymysli/vclu/issues/418)).
- Komenda zostawiona na brokerze MQTT jako retained nie jest już wykonywana; usuniesz ją przez `mosquitto_pub -r -n -t <temat>` ([#416](https://github.com/Domktorymysli/vclu/issues/416)).

**Nowe**
- Most Matter w samym vclu, bez dodatkowego serwera: światła, światła kolorowe, rolety z lamelami, termostaty grzania i chłodzenia, wentylatory, sceny oraz czujniki temperatury, światła, otwarcia i ruchu w Apple Home, Google Home, Aleksie i Home Assistancie. Domyślnie wyłączony; włączasz go na stronie Matter, każde parowanie ma nowy kod. Zbudowany na [vclu-loom](https://github.com/Domktorymysli/vclu-loom) ([#428](https://github.com/Domktorymysli/vclu/issues/428)).
- Co widzi każda osoba: na stronie Dostęp wybierasz rolę i widzisz urządzenia i dashboardy, które dostanie w aplikacji, co jest pominięte i co zmienić ([#442](https://github.com/Domktorymysli/vclu/issues/442)).
- Harmonogramy zdarzeń Grentona: odczyt i zmiana reguł w modułach i na nowym kaflu dashboardu; dashboard z myGrenton przenosi ten kafel ([#438](https://github.com/Domktorymysli/vclu/issues/438)).
- Obrazki w aplikacjach na telefon: obrazki z biblioteki na dashboardach udostępnionych przez chmurę widać w aplikacjach, w rozmiarze dopasowanym do telefonu ([#441](https://github.com/Domktorymysli/vclu/issues/441)).
- Układy na tablety ścienne: sekcje obok siebie przez `section:part('half')` i nagłówek w bocznej kolumnie ([#401](https://github.com/Domktorymysli/vclu/issues/401)).
- Strony HomeKit i MQTT ustawiają dostęp obiektów w tej samej tabeli co strona Dostęp; zmiany w HomeKit działają bez restartu ([#443](https://github.com/Domktorymysli/vclu/issues/443)).

**Bezpieczeństwo**
- `expose():maxOn(sekundy)` wyłącza wyjście po zadanym czasie włączenia, niezależnie od tego, kto je włączył, także przycisk na ścianie; nieudane wyłączenie jest ponawiane i wysyłane jako powiadomienie ([#417](https://github.com/Domktorymysli/vclu/issues/417)).
- Nieznane to nie „wyłączone”: urządzenie bez odczytu albo za CLU, które nie odpowiada, jest niedostępne w HomeKit, Home Assistancie, Matter i na dashboardach ([#418](https://github.com/Domktorymysli/vclu/issues/418)).
- Spóźniona albo powtórzona akcja jest odrzucana: telefon, który po restarcie vclu wyśle impuls bramy jeszcze raz, nie otworzy jej drugi raz ([#419](https://github.com/Domktorymysli/vclu/issues/419)).

**Poprawki**
- Dom z wieloma obiektami szybciej startuje i przeładowuje się, przy tysiącu i więcej obiektów o sekundy ([#457](https://github.com/Domktorymysli/vclu/pull/457)).
- Błąd na kaflu zaczyna się od przyczyny i numeru linii, więc wąski kafel ich nie ucina ([#450](https://github.com/Domktorymysli/vclu/pull/450)).
- Drobne poprawki: bez ustawionej strefy czasowej (goły obraz Dockera) kalendarz i harmonogramy zdarzeń nie pokazują koło północy złego dnia; harmonogram zdarzeń znów czyta reguły po dojściu do limitu timerów; strona Statystyki ma kartę Matter.

**Dla agentów (MCP)**
- Testy szkiców działają jak w domu: dashboardy z rysunkami i obrazkami przechodzą, wywołania Modbus i Satel są na liście, a zajęty dom nie wstrzymuje testu ([#455](https://github.com/Domktorymysli/vclu/pull/455), [#457](https://github.com/Domktorymysli/vclu/pull/457)).
- Agent dostaje listę nazw zarezerwowanych przez vclu (np. `_`), więc pętla w dashboardzie nie psuje już wszystkich kafli ([#451](https://github.com/Domktorymysli/vclu/pull/451)).
- Odpowiedzi o urządzeniach mówią, czy urządzenie jest osiągalne i kiedy ostatnio się zgłosiło; `vclu_matter` podaje stan mostu ([#418](https://github.com/Domktorymysli/vclu/issues/418)).

**Pluginy**
- WebSocket pluginu łączy się z usługą na maszynie z vclu, na porcie, który plugin wymienia ([#338](https://github.com/Domktorymysli/vclu/issues/338)).
- Plugin odróżnia komendę MQTT retained od świeżej ([#416](https://github.com/Domktorymysli/vclu/issues/416)).
- Plugin nie zmieni limitów, które ustawiasz na jego urządzeniach, np. `:maxOn` ([#454](https://github.com/Domktorymysli/vclu/pull/454)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.15.2...v1.16.0

## v1.15.2 (2026-12-15)

### English

**Highlights:** Home Assistant gets vclu's entities back after the MQTT broker or Home Assistant restarts, without restarting vclu.

**Fixes**
- When vclu connects to the MQTT broker again (after a broker restart, or to a broker that started after vclu), it publishes the discovery and current states of the visible entities again. Before, a broker without persistence that restarted, or one unreachable while vclu started, left the entities unavailable in Home Assistant until vclu was restarted ([#434](https://github.com/Domktorymysli/vclu/issues/434)).
- When Home Assistant starts and announces itself `online` on `homeassistant/status`, vclu publishes the entities again. It waits 1–5 s and publishes at most once a minute; hidden entities stay hidden and read-only ones stay read-only. A module's own subscription to `homeassistant/status` keeps working ([#434](https://github.com/Domktorymysli/vclu/issues/434)).
- The log shows one line per republish, `[HA] republished discovery for N objects after reconnect`; the per-entity "Object exposed" lines are now at debug level ([#434](https://github.com/Domktorymysli/vclu/issues/434)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.15.1...v1.15.2

### Po polsku

**Najważniejsze:** encje vclu wracają do Home Assistanta po restarcie brokera MQTT albo samego Home Assistanta, bez restartu vclu.

**Poprawki**
- Gdy vclu ponownie połączy się z brokerem MQTT (po jego restarcie albo gdy broker wstał później niż vclu), znów publikuje discovery i bieżące stany widocznych encji. Wcześniej broker bez persistence po restarcie albo broker niedostępny przy starcie vclu zostawiał encje w Home Assistancie jako niedostępne aż do restartu vclu ([#434](https://github.com/Domktorymysli/vclu/issues/434)).
- Gdy Home Assistant wstanie i ogłosi `online` na `homeassistant/status`, vclu publikuje encje ponownie. Czeka 1–5 s i robi to najwyżej raz na minutę; ukryte encje zostają ukryte, a tylko do odczytu zostają tylko do odczytu. Własna subskrypcja `homeassistant/status` w module dalej działa ([#434](https://github.com/Domktorymysli/vclu/issues/434)).
- W logu jest jedna linia na ponowną publikację, `[HA] republished discovery for N objects after reconnect`; linie „Object exposed” dla każdej encji są teraz na poziomie debug ([#434](https://github.com/Domktorymysli/vclu/issues/434)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.15.1...v1.15.2

## v1.15.1 (2026-12-15)

### English

**Highlights:** draft tests no longer run out of time on slower machines and in large homes.

**Fixes**
- Testing a module before it goes live (`vclu_draft_test`) gives the module its full 5 s. Starting the test environment has its own 15 s, so on a slower machine or in a home with hundreds of modules the test no longer stops before the module runs. When the start itself is too slow, the agent is told it is the machine, not the module ([#431](https://github.com/Domktorymysli/vclu/issues/431)).
- The test result shows where the time went (`timing`: start, live objects, runtime, Object Manager files, the module), so a slow test can be reported with numbers ([#431](https://github.com/Domktorymysli/vclu/issues/431)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.15.0...v1.15.1

### Po polsku

**Najważniejsze:** testy modułów przestają się kończyć przekroczeniem czasu na wolniejszych komputerach i w dużych instalacjach.

**Poprawki**
- Test modułu przed wdrożeniem (`vclu_draft_test`) daje samemu modułowi pełne 5 s. Start środowiska testowego ma osobne 15 s, więc na wolniejszym komputerze albo przy setkach modułów test nie kończy się, zanim moduł w ogóle ruszy. Gdy za wolny jest sam start, asystent dostaje informację, że to wina maszyny, a nie modułu ([#431](https://github.com/Domktorymysli/vclu/issues/431)).
- Wynik testu pokazuje, gdzie poszedł czas (`timing`: start, obiekty z vclu, runtime, pliki z Object Managera, moduł), więc wolny test można zgłosić z konkretnymi liczbami ([#431](https://github.com/Domktorymysli/vclu/issues/431)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.15.0...v1.15.1

## v1.15.0 (2026-12-11)

### English

**Highlights:** drawn widgets of your own and from plugins (an aquarium to start), a picture library for dashboards, and Object Manager stops asking to set vclu's clock.

**Before you update**
- Scripts reading the CLU date get `2026-12-08` (year first) and time `09:05:03` with leading zeros ([#381](https://github.com/Domktorymysli/vclu/issues/381)).
- A dashboard wallpaper must be a library picture, a `/path` or an `https://` address; `http://` is dropped ([#372](https://github.com/Domktorymysli/vclu/issues/372)).
- Your own scripts uploading files to the panel send the `X-CSRF-Token` header ([#372](https://github.com/Domktorymysli/vclu/issues/372)).

**New**
- Drawn widgets: draw your own tile in Lua (`section:scene`), or add one a plugin brings with `section:widget`; the aquarium is in the store ([#228](https://github.com/Domktorymysli/vclu/issues/228)).
- Picture library: upload a room photo or floor plan once, use it on any dashboard by name; agents can add pictures too ([#372](https://github.com/Domktorymysli/vclu/issues/372)).
- Another page in a tile (`section:frame`), such as a Grafana panel; it stays on the home network ([#374](https://github.com/Domktorymysli/vclu/issues/374)).
- Plugin devices linked to home objects in the plugin's wizard, no module needed ([#362](https://github.com/Domktorymysli/vclu/issues/362)).
- Plugin store: categories and search; you see before installing when a plugin writes a module ([#366](https://github.com/Domktorymysli/vclu/issues/366)).
- Calendar by voice through vclu cloud: ask what is on, add an event ([#376](https://github.com/Domktorymysli/vclu/pull/376)).
- Dashboards from myGrenton bring the widgets that set a CLU user feature: switch, slider and button ([#390](https://github.com/Domktorymysli/vclu/issues/390)).
- Plugin actions can have optional parameters the voice assistant asks for (`"ask": true`) ([#393](https://github.com/Domktorymysli/vclu/issues/393)).

**Fixes**
- Object Manager no longer asks to set the time on the vclu CLU ([#381](https://github.com/Domktorymysli/vclu/issues/381)).
- Home Assistant keeps working after a project is sent from Object Manager, without restarting vclu ([#380](https://github.com/Domktorymysli/vclu/issues/380)).
- Plugin objects (boneIO) show their name and type in the access lists ([#368](https://github.com/Domktorymysli/vclu/pull/368)).
- The plugin wizard saves edits of devices already on its list ([#399](https://github.com/Domktorymysli/vclu/issues/399)).
- Built with Go 1.26.12, which brings December's fixes to the HTTP server and file uploads ([#397](https://github.com/Domktorymysli/vclu/issues/397)).
- Smaller fixes: `bind` can put a value back when a device did not switch; Object Manager paths (`CLU212345678->DOU0001`) work in `_:get`; plugins get the home's networks and every cookie of a response; the update script finds the latest version when GitHub's API limit is hit.

Full list: https://github.com/Domktorymysli/vclu/compare/v1.14.1...v1.15.0

### Po polsku

**Najważniejsze:** własne rysowane widgety i widgety z pluginów (na start akwarium), biblioteka obrazków do dashboardów, a Object Manager przestaje prosić o ustawienie zegara vclu.

**Przed aktualizacją**
- Skrypty czytające datę CLU dostają `2026-12-08` (najpierw rok), a godzinę `09:05:03` z zerami ([#381](https://github.com/Domktorymysli/vclu/issues/381)).
- Tapeta dashboardu musi być obrazkiem z biblioteki, ścieżką `/…` albo adresem `https://`; `http://` jest pomijany ([#372](https://github.com/Domktorymysli/vclu/issues/372)).
- Własne skrypty wysyłające pliki do panelu muszą dodać nagłówek `X-CSRF-Token` ([#372](https://github.com/Domktorymysli/vclu/issues/372)).

**Nowe**
- Rysowane widgety: własny kafel narysowany w Lua (`section:scene`) albo widget z pluginu przez `section:widget`; akwarium jest w sklepie ([#228](https://github.com/Domktorymysli/vclu/issues/228)).
- Biblioteka obrazków: zdjęcie pokoju czy rzut piętra wgrywasz raz i używasz po nazwie na każdym dashboardzie; agent też może je dodać ([#372](https://github.com/Domktorymysli/vclu/issues/372)).
- Inna strona w kaflu (`section:frame`), np. panel Grafany; działa tylko w sieci domowej ([#374](https://github.com/Domktorymysli/vclu/issues/374)).
- Urządzenia z pluginów łączysz z obiektami domu w kreatorze pluginu, bez pisania modułu ([#362](https://github.com/Domktorymysli/vclu/issues/362)).
- Sklep z pluginami: kategorie i wyszukiwarka; przed instalacją widać, że plugin zapisuje moduł ([#366](https://github.com/Domktorymysli/vclu/issues/366)).
- Kalendarz głosem przez chmurę vclu: zapytaj, co jest w planie, albo dodaj wydarzenie ([#376](https://github.com/Domktorymysli/vclu/pull/376)).
- Dashboardy z myGrenton przenoszą widgety zapisujące cechę użytkownika CLU: przełącznik, suwak i przycisk ([#390](https://github.com/Domktorymysli/vclu/issues/390)).
- Akcje pluginów mogą mieć opcjonalne parametry, o które asystent głosowy dopyta (`"ask": true`) ([#393](https://github.com/Domktorymysli/vclu/issues/393)).

**Poprawki**
- Object Manager nie prosi już o ustawienie czasu na CLU vclu ([#381](https://github.com/Domktorymysli/vclu/issues/381)).
- Home Assistant działa dalej po wysłaniu projektu z Object Managera, bez restartu vclu ([#380](https://github.com/Domktorymysli/vclu/issues/380)).
- Obiekty z pluginów (boneIO) mają na listach dostępu swoją nazwę i typ ([#368](https://github.com/Domktorymysli/vclu/pull/368)).
- Kreator pluginu zapisuje zmiany urządzeń, które już są na jego liście ([#399](https://github.com/Domktorymysli/vclu/issues/399)).
- Zbudowane na Go 1.26.12 z grudniowymi poprawkami serwera HTTP i wysyłania plików ([#397](https://github.com/Domktorymysli/vclu/issues/397)).
- Drobne poprawki: `bind` cofa wartość, gdy urządzenie się nie przełączyło; ścieżki z Object Managera (`CLU212345678->DOU0001`) działają w `_:get`; pluginy dostają sieci domu i wszystkie ciasteczka odpowiedzi; skrypt aktualizacji znajduje najnowszą wersję mimo limitu API GitHuba.

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.14.1...v1.15.0

## v1.14.1 (2026-12-05)

### English

**Highlights:** CLU user features from an Object Manager project.

**Before you update**
- Import the OM project (.omp) again to get the user features ([#355](https://github.com/Domktorymysli/vclu/pull/355)).

**Fixes**
- Importing an OM project (.omp) brings each CLU's user features, so the Grenton page lists them to tick, as after an om.lua ([#355](https://github.com/Domktorymysli/vclu/pull/355)).
- "Add by name" lists every imported CLU with its project name, not only CLUs with objects in vclu ([#355](https://github.com/Domktorymysli/vclu/pull/355)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.14.0...v1.14.1

### Po polsku

**Najważniejsze:** cechy użytkownika CLU z projektu Object Managera.

**Przed aktualizacją**
- Zaimportuj ponownie projekt OM (.omp), żeby dostać cechy użytkownika ([#355](https://github.com/Domktorymysli/vclu/pull/355)).

**Poprawki**
- Import projektu OM (.omp) wczytuje cechy użytkownika każdego CLU. Strona Grenton pokazuje je do zaznaczenia, tak jak po wgraniu om.lua ([#355](https://github.com/Domktorymysli/vclu/pull/355)).
- „Dodaj po nazwie” pokazuje wszystkie zaimportowane CLU z nazwami z projektu, a nie tylko te, z których vclu ma obiekty ([#355](https://github.com/Domktorymysli/vclu/pull/355)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.14.0...v1.14.1

## v1.14.0 (2026-12-05)

### English

**Highlights:** updates straight from the panel. Automations written in the panel, by an AI agent or in the app, with one switch for the home. CLU user features as vclu objects.

**Before you update**
- From 1.13, update once by hand (command or apt). The panel's update button works from 1.14 on ([#199](https://github.com/Domktorymysli/vclu/issues/199)).
- Home Assistant: `binary_sensor` is now a binary sensor (on/off), and its entity id changes from `sensor.*` to `binary_sensor.*`. Fix the HA automations and cards that use it ([#332](https://github.com/Domktorymysli/vclu/issues/332)).
- Plugin authors: a second `plugin:mqttSubscribe` on the same topic now adds to the first instead of replacing it ([#304](https://github.com/Domktorymysli/vclu/issues/304)).

**New**
- Update from the panel on `install.sh` and .deb installs. The steps show live, and a version that doesn't start is rolled back ([#199](https://github.com/Domktorymysli/vclu/issues/199)).
- Automations: small Lua scripts in their own sandbox, checked and simulated before they run. One switch for the home, and a setting per AI bot and for the app ([#347](https://github.com/Domktorymysli/vclu/issues/347)).
- CLU user features as objects. Tick them on the Grenton page. The CLU reports their changes, and they keep history and reach Home Assistant ([#281](https://github.com/Domktorymysli/vclu/issues/281)).
- `bind(a, b)` keeps two objects in step. `CLU:bind` keeps a user feature equal to an object, also after the CLU restarts ([#222](https://github.com/Domktorymysli/vclu/issues/222), [#235](https://github.com/Domktorymysli/vclu/issues/235)).
- Meters: `expose` types `power`, `energy`, `voltage`, `current` for the Home Assistant Energy dashboard ([#312](https://github.com/Domktorymysli/vclu/issues/312)).
- Button presses: the `click` type shows single, double and long presses in Home Assistant and Apple Home ([#323](https://github.com/Domktorymysli/vclu/issues/323)).
- Cameras: a double click opens a fast full-screen view, and the app at home plays the camera's RTSP stream ([#310](https://github.com/Domktorymysli/vclu/issues/310)).
- Plugin actions in the app and by voice, allowed by a line in your module, with roles and a PIN ([#317](https://github.com/Domktorymysli/vclu/issues/317)).
- Plugin wizard: sign in with a QR code or a code from the phone ([#288](https://github.com/Domktorymysli/vclu/issues/288)).

**Fixes**
- Sync no longer leaves old sessions on a CLU. The default batch size is 8 ([#276](https://github.com/Domktorymysli/vclu/issues/276)).
- vclu doesn't read a feature the CLU's firmware lacks, which could reset the CLU ([#67](https://github.com/Domktorymysli/vclu/issues/67)).
- vclu answers Object Manager's TFTP from port 69, as a CLU does, so a firewall or NAT (Docker on Synology) doesn't drop it ([#273](https://github.com/Domktorymysli/vclu/issues/273)).
- A stopped plugin no longer empties HomeKit ([#324](https://github.com/Domktorymysli/vclu/issues/324)).
- A new plugin version shows at once, not after 15 minutes ([#345](https://github.com/Domktorymysli/vclu/issues/345)).
- Small ones: the Lua editor works on a phone, the calendar's `edit` event says who changed it, `bars` from a function, `vclu_registry` lists objects nothing exposes, plugins get MQTT over TLS and UDP listening, installing a plugin that reads every device's Home Assistant announcements warns about it, and long names fit the access table ([#334](https://github.com/Domktorymysli/vclu/issues/334), [#298](https://github.com/Domktorymysli/vclu/issues/298), [#341](https://github.com/Domktorymysli/vclu/issues/341), [#322](https://github.com/Domktorymysli/vclu/issues/322)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.13.1...v1.14.0

### Po polsku

**Najważniejsze:** aktualizacja prosto z panelu. Automatyzacje pisane w panelu, przez agenta AI albo w aplikacji, z jednym przełącznikiem dla domu. Cechy użytkownika CLU jako obiekty vclu.

**Przed aktualizacją**
- Z 1.13 trzeba raz zaktualizować się ręcznie, poleceniem albo przez apt. Przycisk aktualizacji w panelu działa od 1.14 ([#199](https://github.com/Domktorymysli/vclu/issues/199)).
- Home Assistant: `binary_sensor` jest teraz binarnym czujnikiem (on/off), a identyfikator encji zmienia się z `sensor.*` na `binary_sensor.*`. Trzeba poprawić automatyzacje i karty w HA, które go używają ([#332](https://github.com/Domktorymysli/vclu/issues/332)).
- Autorzy pluginów: druga funkcja `plugin:mqttSubscribe` na ten sam temat dokłada się do pierwszej, zamiast ją zastępować ([#304](https://github.com/Domktorymysli/vclu/issues/304)).

**Nowe**
- Aktualizacja z panelu dla instalacji z `install.sh` i .deb. Kroki widać na bieżąco, a wersja, która nie wystartuje, jest cofana ([#199](https://github.com/Domktorymysli/vclu/issues/199)).
- Automatyzacje: małe skrypty Lua we własnej piaskownicy, sprawdzane i symulowane przed uruchomieniem. Jeden przełącznik dla domu i ustawienie dla każdego bota AI i dla aplikacji ([#347](https://github.com/Domktorymysli/vclu/issues/347)).
- Cechy użytkownika CLU jako obiekty. Zaznacza się je na stronie Grenton. CLU zgłasza ich zmiany, mają historię i trafiają do Home Assistant ([#281](https://github.com/Domktorymysli/vclu/issues/281)).
- `bind(a, b)` trzyma dwa obiekty w tej samej wartości. `CLU:bind` trzyma cechę użytkownika równą obiektowi, także po restarcie CLU ([#222](https://github.com/Domktorymysli/vclu/issues/222), [#235](https://github.com/Domktorymysli/vclu/issues/235)).
- Liczniki: typy `power`, `energy`, `voltage`, `current` w `expose` dla panelu Energia w Home Assistant ([#312](https://github.com/Domktorymysli/vclu/issues/312)).
- Naciśnięcia przycisku: typ `click` pokazuje pojedyncze, podwójne i długie naciśnięcia w Home Assistant i w aplikacji Dom ([#323](https://github.com/Domktorymysli/vclu/issues/323)).
- Kamery: podwójne kliknięcie otwiera szybki podgląd na pełnym ekranie, a aplikacja w domu odtwarza strumień RTSP z kamery ([#310](https://github.com/Domktorymysli/vclu/issues/310)).
- Akcje pluginów w aplikacji i głosem, udostępniane linią w module, z rolami i PIN-em ([#317](https://github.com/Domktorymysli/vclu/issues/317)).
- Kreator pluginu: logowanie kodem QR albo kodem z telefonu ([#288](https://github.com/Domktorymysli/vclu/issues/288)).

**Poprawki**
- Synchronizacja nie zostawia na CLU starych sesji. Domyślna paczka to 8 ([#276](https://github.com/Domktorymysli/vclu/issues/276)).
- vclu nie czyta cechy, której nie ma firmware CLU. Taki odczyt mógł zresetować CLU ([#67](https://github.com/Domktorymysli/vclu/issues/67)).
- vclu odpowiada na TFTP z Object Managera z portu 69, jak CLU, więc firewall ani NAT (Docker na Synology) tego nie gubią ([#273](https://github.com/Domktorymysli/vclu/issues/273)).
- Zatrzymany plugin nie opróżnia już HomeKit ([#324](https://github.com/Domktorymysli/vclu/issues/324)).
- Nowa wersja pluginu jest widoczna od razu, a nie po 15 minutach ([#345](https://github.com/Domktorymysli/vclu/issues/345)).
- Drobne: edytor Lua działa na telefonie, zdarzenie `edit` kalendarza mówi, kto zmienił, `bars` z funkcji, `vclu_registry` pokazuje niewystawione obiekty, pluginy dostają MQTT z TLS i nasłuch UDP, instalacja pluginu, który czyta ogłoszenia Home Assistant wszystkich urządzeń, ostrzega o tym, długie nazwy mieszczą się w tabeli dostępu ([#334](https://github.com/Domktorymysli/vclu/issues/334), [#298](https://github.com/Domktorymysli/vclu/issues/298), [#341](https://github.com/Domktorymysli/vclu/issues/341), [#322](https://github.com/Domktorymysli/vclu/issues/322)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.13.1...v1.14.0

## v1.13.1 (2026-11-28)

### English

**Highlights:** plugins 2.0: permissions that control what a plugin connects to. Every plugin is closed in its own box, with its permissions in plain sight. Also: schedules edited from a dashboard and the app, and a notification bell.

**Before you update**
- Old plugins keep working. Official plugins have new versions, update them on the plugins page and confirm their permissions ([#205](https://github.com/Domktorymysli/vclu/issues/205)).
- A plugin with capitals in its id won't load. Uninstall it and install it again ([#205](https://github.com/Domktorymysli/vclu/issues/205)).

**New**
- Plugin permissions. A plugin declares which servers, devices and MQTT topics it connects to. You see them at install, and an update that wants more waits for "Allow" ([#205](https://github.com/Domktorymysli/vclu/issues/205)).
- A plugin can be limited to chosen addresses and topics. Each one runs in its own sandbox ([#206](https://github.com/Domktorymysli/vclu/pull/206)).
- Plugin wizard (prototype). Settings, finding devices in the house, and a preview of the module code changes before saving ([#247](https://github.com/Domktorymysli/vclu/issues/247)).
- A plugin can have its own dashboard and actions you run from the app or through an agent ([#206](https://github.com/Domktorymysli/vclu/pull/206)).
- New protocols for plugins: UDP, TCP, telnet, WebSocket, serial port and talking to a CLU directly. Plus `Crypto` (AES, HMAC, SHA) in plugins and modules ([#240](https://github.com/Domktorymysli/vclu/issues/240), [#257](https://github.com/Domktorymysli/vclu/issues/257)).
- Schedules edited from a dashboard and the app. Select a stretch, move its ends or the whole stretch, change the value ([#268](https://github.com/Domktorymysli/vclu/issues/268)).
- Notification bell: new version, plugin updates, modules that don't load, failed logins ([#248](https://github.com/Domktorymysli/vclu/issues/248)).
- GATE MODBUS from the OM import. Objects become devices, not yet checked on a real GATE MODBUS ([#278](https://github.com/Domktorymysli/vclu/issues/278)).
- After 5 failed logins you have to wait a moment. Start page sections can be folded ([#255](https://github.com/Domktorymysli/vclu/pull/255)).
- Security record and SBOMs with every release ([#261](https://github.com/Domktorymysli/vclu/issues/261)).

**Fixes**
- Readable statistics charts in the light theme, thanks @osieckiAdam ([#280](https://github.com/Domktorymysli/vclu/pull/280)).
- Alarms, locks and gates shared to the cloud by the agent stay behind a PIN ([#274](https://github.com/Domktorymysli/vclu/issues/274)).
- No false MQTT warnings at start ([#256](https://github.com/Domktorymysli/vclu/pull/256)).
- Small ones: WebSocket library with the GO-2026-6278 fix, `plugin:mqttPublish` works, clearer message about a missing permission ([#272](https://github.com/Domktorymysli/vclu/pull/272)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.12.0...v1.13.1

### Po polsku

**Najważniejsze:** pluginy 2.0: uprawnienia, które pozwalają kontrolować, z czym łączy się plugin. Każdy plugin jest zamknięty we własnym pudełku z widocznymi uprawnieniami. Do tego edycja harmonogramów z dashboardu i aplikacji oraz dzwonek z powiadomieniami.

**Przed aktualizacją**
- Stare pluginy działają dalej. Oficjalne mają nowe wersje, warto je zaktualizować na stronie pluginów i potwierdzić uprawnienia ([#205](https://github.com/Domktorymysli/vclu/issues/205)).
- Plugin z wielkimi literami w identyfikatorze się nie załaduje. Trzeba go odinstalować i zainstalować jeszcze raz ([#205](https://github.com/Domktorymysli/vclu/issues/205)).

**Nowe**
- Uprawnienia pluginów. Plugin deklaruje, z jakimi serwerami, urządzeniami i tematami MQTT się łączy. Widać to przy instalacji, a aktualizacja, która chce więcej, czeka na „Zezwól” ([#205](https://github.com/Domktorymysli/vclu/issues/205)).
- Plugin można ograniczyć do wybranych adresów i tematów. Każdy działa we własnej piaskownicy ([#206](https://github.com/Domktorymysli/vclu/pull/206)).
- Kreator pluginu (prototyp). Ustawienia, wyszukiwanie urządzeń w domu i podgląd zmian w kodzie modułu przed zapisem ([#247](https://github.com/Domktorymysli/vclu/issues/247)).
- Plugin może mieć własny dashboard i akcje, które da się wywołać z aplikacji albo przez agenta ([#206](https://github.com/Domktorymysli/vclu/pull/206)).
- Nowe protokoły w pluginach: UDP, TCP, telnet, WebSocket, port szeregowy i bezpośrednia komunikacja z CLU. Do tego `Crypto` (AES, HMAC, SHA) w pluginach i modułach ([#240](https://github.com/Domktorymysli/vclu/issues/240), [#257](https://github.com/Domktorymysli/vclu/issues/257)).
- Edycja harmonogramów z dashboardu i aplikacji. Zaznaczasz odcinek, przesuwasz końce albo cały odcinek i zmieniasz wartość ([#268](https://github.com/Domktorymysli/vclu/issues/268)).
- Dzwonek z powiadomieniami: nowa wersja, aktualizacje pluginów, moduły, które się nie ładują, nieudane logowania ([#248](https://github.com/Domktorymysli/vclu/issues/248)).
- Import GATE MODBUS z OM. Obiekty stają się urządzeniami, jeszcze niesprawdzone na prawdziwym GATE MODBUS ([#278](https://github.com/Domktorymysli/vclu/issues/278)).
- Po 5 nieudanych logowaniach trzeba chwilę odczekać. Sekcje strony startowej można zwijać ([#255](https://github.com/Domktorymysli/vclu/pull/255)).
- Rekord bezpieczeństwa i SBOM-y przy każdym wydaniu ([#261](https://github.com/Domktorymysli/vclu/issues/261)).

**Poprawki**
- Czytelne wykresy statystyk w jasnym motywie, dzięki @osieckiAdam ([#280](https://github.com/Domktorymysli/vclu/pull/280)).
- Alarmy, zamki i bramy udostępnione przez agenta w chmurze zostają za PIN-em ([#274](https://github.com/Domktorymysli/vclu/issues/274)).
- Bez fałszywych ostrzeżeń MQTT przy starcie ([#256](https://github.com/Domktorymysli/vclu/pull/256)).
- Drobne: biblioteka WebSocket z poprawką GO-2026-6278, działający `plugin:mqttPublish`, czytelniejszy komunikat o brakującym uprawnieniu ([#272](https://github.com/Domktorymysli/vclu/pull/272)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.12.0...v1.13.1

## v1.12.0 (2026-11-21)

### English

**Highlights:** import the whole Object Manager project (.omp), with your myGrenton screens as dashboards; GATE Alarm objects; the Grenton app on iPhone works with vclu.

**Before you update**
- Temperature, humidity and light sensors from the OM import now report only real changes (0.2 °C, 1 %, 5 lx, or every 10 min); `ExposedObjects:defaults(path, { filter = false })` in a module brings every reading back ([#192](https://github.com/Domktorymysli/vclu/issues/192)).

**New**
- Object Manager project import: put the `.omp` on the OM Files tab, check the preview, import. Importing again is safe and keeps a backup ([#178](https://github.com/Domktorymysli/vclu/issues/178)).
- myGrenton screens from the project become vclu dashboards, behind the panel login ([#219](https://github.com/Domktorymysli/vclu/issues/219)).
- GATE Alarm objects (Satel, Jablotron) from the OM import. Disarming is off until you turn it on in `.vclu.json` ([#214](https://github.com/Domktorymysli/vclu/issues/214)).
- Slat slider on a single blind tile, not only on the group ([#227](https://github.com/Domktorymysli/vclu/issues/227)).
- HTTP Digest login in Lua and plugins, e.g. for Hikvision intercoms ([#232](https://github.com/Domktorymysli/vclu/issues/232)).
- The agent reads event bindings and CLU scripts from the project ([#178](https://github.com/Domktorymysli/vclu/issues/178)).
- The cloud tells a gate or a garage door from a blind ([#236](https://github.com/Domktorymysli/vclu/pull/236)).

**Fixes**
- The Grenton app on iPhone switches vclu objects and shows their state ([#253](https://github.com/Domktorymysli/vclu/pull/253)).
- Grenton apps get every state change from vclu, not only the first values ([#246](https://github.com/Domktorymysli/vclu/pull/246)).
- Rollers on the first firmware (fv01) move from vclu, Home Assistant and HomeKit ([#186](https://github.com/Domktorymysli/vclu/issues/186)).
- A roller at its end no longer stays "opening" ([#224](https://github.com/Domktorymysli/vclu/issues/224)).
- An om.lua import works at once, without a manual reload ([#226](https://github.com/Domktorymysli/vclu/issues/226)).
- Smaller fixes: an unknown switch state shows as unknown in Home Assistant and HomeKit, not off; Home Assistant gets only device classes it accepts; the agent moves a blind to a position ([#252](https://github.com/Domktorymysli/vclu/pull/252)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.11.0...v1.12.0

### Po polsku

**Najważniejsze:** import całego projektu Object Managera (.omp) razem z ekranami myGrenton jako dashboardami; obiekty GATE Alarm; aplikacja Grentona na iPhonie działa z vclu.

**Przed aktualizacją**
- Czujniki temperatury, wilgotności i światła z importu OM wysyłają teraz tylko prawdziwe zmiany (0,2 °C, 1 %, 5 lx albo co 10 min); `ExposedObjects:defaults(path, { filter = false })` w module przywraca każdy odczyt ([#192](https://github.com/Domktorymysli/vclu/issues/192)).

**Nowe**
- Import projektu Object Managera: wrzuć `.omp` na zakładce Pliki OM, sprawdź podgląd, zaimportuj. Ponowny import jest bezpieczny i robi kopię ([#178](https://github.com/Domktorymysli/vclu/issues/178)).
- Ekrany myGrenton z projektu stają się dashboardami vclu, za logowaniem do panelu ([#219](https://github.com/Domktorymysli/vclu/issues/219)).
- Obiekty GATE Alarm (Satel, Jablotron) z importu OM. Rozbrajanie jest wyłączone, dopóki nie włączysz go w `.vclu.json` ([#214](https://github.com/Domktorymysli/vclu/issues/214)).
- Suwak lamel na pojedynczym kaflu rolety, nie tylko w grupie ([#227](https://github.com/Domktorymysli/vclu/issues/227)).
- Logowanie HTTP Digest w Lua i pluginach, np. do domofonów Hikvision ([#232](https://github.com/Domktorymysli/vclu/issues/232)).
- Agent widzi powiązania zdarzeń i skrypty CLU z projektu ([#178](https://github.com/Domktorymysli/vclu/issues/178)).
- Chmura odróżnia bramę i garaż od rolety ([#236](https://github.com/Domktorymysli/vclu/pull/236)).

**Poprawki**
- Aplikacja Grentona na iPhonie włącza obiekty vclu i pokazuje ich stan ([#253](https://github.com/Domktorymysli/vclu/pull/253)).
- Aplikacje Grentona dostają z vclu każdą zmianę stanu, a nie tylko wartości na start ([#246](https://github.com/Domktorymysli/vclu/pull/246)).
- Rolety na pierwszym firmware (fv01) ruszają z vclu, Home Assistanta i HomeKit ([#186](https://github.com/Domktorymysli/vclu/issues/186)).
- Roleta w krańcowym położeniu nie wisi już jako „otwiera się” ([#224](https://github.com/Domktorymysli/vclu/issues/224)).
- Import om.lua działa od razu, bez ręcznego przeładowania ([#226](https://github.com/Domktorymysli/vclu/issues/226)).
- Drobne poprawki: nieznany stan przełącznika w Home Assistancie i HomeKit jest nieznany, a nie wyłączony; Home Assistant dostaje tylko klasy urządzeń, które przyjmuje; agent ustawia roletę na pozycję ([#252](https://github.com/Domktorymysli/vclu/pull/252)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.11.0...v1.12.0

## v1.11.0 (2026-11-14)

### English

**Highlights:** the vclu mobile app for Android and vclu cloud! How to start: https://docs.vclu.pl/docs/tutorials/tutorial-20-chmura/

**Before you update**
- Debug lines no longer go to the system log by default; set `"log": { "level": "debug" }` in `.vclu.json` to keep them ([#194](https://github.com/Domktorymysli/vclu/issues/194)).
- The "Remote access" profile on the Access page is gone; an access file that still uses it loads without it ([#223](https://github.com/Domktorymysli/vclu/pull/223)).

**New**
- vclu cloud and the vclu app for Android: pair vclu on the Cloud page, then see and control your home from the phone, with an account for every household member; at home the app connects to vclu directly on port 9443 (in Docker without host networking add `-p 9443:9443`) ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- You decide what the cloud shows: the Cloud column on the Access page, or `:remote()` in Lua with roles, PIN or confirmation per device ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- Push notifications with buttons and voice commands in the app, for devices you share ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- Gates and intercoms: `pulse` makes "open" one short pulse of the relay, from every app and voice ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- A dashboard PIN locks after 5 wrong tries, from 30 s up to an hour ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- Dashboards update live instead of every few seconds ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- Disk space on the status page, with a warning before the disk fills; history makes room by itself ([#196](https://github.com/Domktorymysli/vclu/issues/196)).
- An API for a CLU's user features: `CLU:get("name")` reads one, `CLU:set("name", value)` sets it ([#217](https://github.com/Domktorymysli/vclu/issues/217)).
- Log level for the system log in `.vclu.json`; quieter logs by default ([#194](https://github.com/Domktorymysli/vclu/issues/194)).

**Fixes**
- The panel is readable in the light theme: code snippets and the Dashboards page, thanks @osieckiAdam ([#198](https://github.com/Domktorymysli/vclu/pull/198)).
- `hidden = true` keeps an object hidden also when `exposeRegistry()` runs ([#213](https://github.com/Domktorymysli/vclu/pull/213)).
- A script too long for a CLU is refused at once instead of timing out ([#217](https://github.com/Domktorymysli/vclu/issues/217)).
- Smaller fixes: the name written "vclu" across the panel ([#212](https://github.com/Domktorymysli/vclu/pull/212)); `expose(obj)` and `obj:expose()` behave the same; no scrollbar in the collapsed menu.

Full list: https://github.com/Domktorymysli/vclu/compare/v1.10.0...v1.11.0

### Po polsku

**Najważniejsze:** mobilna aplikacja na Androida oraz vclu cloud! Jak zacząć: https://docs.vclu.pl/docs/tutorials/tutorial-20-chmura/

**Przed aktualizacją**
- Linie debug domyślnie nie trafiają już do logu systemowego; żeby je zachować, ustaw `"log": { "level": "debug" }` w `.vclu.json` ([#194](https://github.com/Domktorymysli/vclu/issues/194)).
- Profil „Dostęp zdalny” na stronie Dostęp zniknął; plik dostępu, który go używa, wczyta się bez niego ([#223](https://github.com/Domktorymysli/vclu/pull/223)).

**Nowe**
- vclu cloud i aplikacja vclu na Androida: sparuj vclu na stronie Chmura i steruj domem z telefonu, z kontem dla każdego domownika; w domu aplikacja łączy się z vclu bezpośrednio przez port 9443 (w Dockerze bez sieci hosta dodaj `-p 9443:9443`) ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- Ty decydujesz, co widać w chmurze: kolumna Chmura na stronie Dostęp albo `:remote()` w Lua z rolami, PIN-em lub potwierdzeniem ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- Powiadomienia push z przyciskami i polecenia głosowe w aplikacji, dla udostępnionych urządzeń ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- Bramy i domofony: `pulse` sprawia, że „otwórz” to jeden krótki impuls przekaźnika, z każdej aplikacji i głosem ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- PIN dashboardu blokuje się po 5 błędnych próbach, od 30 s do godziny ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- Dashboardy odświeżają się na żywo, a nie co kilka sekund ([#223](https://github.com/Domktorymysli/vclu/pull/223)).
- Miejsce na dysku na stronie statusu, z ostrzeżeniem, zanim dysk się zapełni; historia sama robi miejsce ([#196](https://github.com/Domktorymysli/vclu/issues/196)).
- API do cech użytkownika CLU: `CLU:get("nazwa")` odczytuje cechę, `CLU:set("nazwa", wartość)` ją ustawia ([#217](https://github.com/Domktorymysli/vclu/issues/217)).
- Poziom logowania do logu systemowego w `.vclu.json`; domyślnie mniej szumu ([#194](https://github.com/Domktorymysli/vclu/issues/194)).

**Poprawki**
- Panel jest czytelny w jasnym motywie: fragmenty kodu i strona Dashboardy, dzięki @osieckiAdam ([#198](https://github.com/Domktorymysli/vclu/pull/198)).
- `hidden = true` ukrywa obiekt także wtedy, gdy działa `exposeRegistry()` ([#213](https://github.com/Domktorymysli/vclu/pull/213)).
- Skrypt za długi dla CLU jest odrzucany od razu, zamiast czekać na timeout ([#217](https://github.com/Domktorymysli/vclu/issues/217)).
- Drobne poprawki: nazwa „vclu” w całym panelu ([#212](https://github.com/Domktorymysli/vclu/pull/212)); `expose(obj)` i `obj:expose()` działają tak samo; brak paska przewijania w zwiniętym menu.

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.10.0...v1.11.0

## v1.10.0 (2026-11-08)

### English

**Highlights:** thermostats in Apple Home; slat tilt for Grenton blinds in Home Assistant; dashboards in the viewer's language; Debian packages and an APT repository.

**Before you update**
- MQTT carries only exposed objects, under `vclu/exposed/...`; the old `vclu/<clu>/...` topics are gone. Home Assistant entities keep working. A Node-RED flow or YAML on the old topics must move; a Grenton thermostat from the import needs `expose(th, "climate", ...)` ([#189](https://github.com/Domktorymysli/vclu/pull/189)).
- A Lua callback running over 60 s is stopped instead of freezing vCLU; split a deliberately long wait into steps ([#114](https://github.com/Domktorymysli/vclu/issues/114)).
- Blinds with slats: import om.lua again to get the tilt ([#175](https://github.com/Domktorymysli/vclu/issues/175)).

**New**
- An exposed thermostat is a Thermostat in Apple Home: temperature, target, heat or cool; it appears as a new accessory, rooms of the others stay ([#62](https://github.com/Domktorymysli/vclu/issues/62)).
- Tilt slider for Grenton blinds with slats in Home Assistant and on dashboards ([#175](https://github.com/Domktorymysli/vclu/issues/175)).
- Dashboards in the viewer's language: states, buttons, calendar, dates and numbers; `?lang=en` or `?lang=pl` picks it ([#85](https://github.com/Domktorymysli/vclu/issues/85)).
- `VirtualThermostat` with `lease`: the CLU switches the heating off by itself when vCLU dies ([#144](https://github.com/Domktorymysli/vclu/issues/144)).
- `cal:isDay()` and `cal:isNight()` from sunrise and sunset, with offsets ([#171](https://github.com/Domktorymysli/vclu/issues/171)).
- Debian packages for amd64, arm64 and armhf; with the APT repository vCLU updates with `apt upgrade` ([#183](https://github.com/Domktorymysli/vclu/pull/183)).
- `expose(..., { mqtt = false })` takes an object off MQTT entirely ([#189](https://github.com/Domktorymysli/vclu/pull/189)).

**Fixes**
- Smaller fixes: releases are scanned for known vulnerabilities before publishing ([#168](https://github.com/Domktorymysli/vclu/issues/168)); AI docs on what `VirtualThermostat` guards against ([#147](https://github.com/Domktorymysli/vclu/issues/147)); agents pointed to `VirtualPresence` for motion lights.

Full list: https://github.com/Domktorymysli/vclu/compare/v1.9.0...v1.10.0

### Po polsku

**Najważniejsze:** termostaty w Apple Home; lamele rolet Grentona w Home Assistant; dashboardy w języku oglądającego; paczki Debiana i repozytorium APT.

**Przed aktualizacją**
- MQTT przenosi tylko wystawione obiekty, pod `vclu/exposed/...`; stare tematy `vclu/<clu>/...` zniknęły. Encje w Home Assistant działają dalej. Przepływ Node-RED albo YAML na starych tematach trzeba przenieść; termostat Grentona z importu wymaga `expose(th, "climate", ...)` ([#189](https://github.com/Domktorymysli/vclu/pull/189)).
- Callback Lua działający dłużej niż 60 s jest zatrzymywany, zamiast zawieszać vCLU; celowo długie czekanie podziel na kroki ([#114](https://github.com/Domktorymysli/vclu/issues/114)).
- Rolety z lamelami: zaimportuj ponownie om.lua, żeby dostać lamele ([#175](https://github.com/Domktorymysli/vclu/issues/175)).

**Nowe**
- Wystawiony termostat jest termostatem w Apple Home: temperatura, nastawa, grzanie albo chłodzenie; pojawia się jako nowe akcesorium, pokoje pozostałych zostają ([#62](https://github.com/Domktorymysli/vclu/issues/62)).
- Suwak lamel dla rolet Grentona z lamelami w Home Assistant i na dashboardzie ([#175](https://github.com/Domktorymysli/vclu/issues/175)).
- Dashboardy w języku oglądającego: stany, przyciski, kalendarz, daty i liczby; `?lang=en` albo `?lang=pl` wybiera język ([#85](https://github.com/Domktorymysli/vclu/issues/85)).
- `VirtualThermostat` z `lease`: CLU sam wyłączy grzanie, gdy vCLU przestanie działać ([#144](https://github.com/Domktorymysli/vclu/issues/144)).
- `cal:isDay()` i `cal:isNight()` ze wschodu i zachodu słońca, z przesunięciami ([#171](https://github.com/Domktorymysli/vclu/issues/171)).
- Paczki Debiana dla amd64, arm64 i armhf; z repozytorium APT vCLU aktualizuje się przez `apt upgrade` ([#183](https://github.com/Domktorymysli/vclu/pull/183)).
- `expose(..., { mqtt = false })` zdejmuje obiekt z MQTT całkowicie ([#189](https://github.com/Domktorymysli/vclu/pull/189)).

**Poprawki**
- Drobne poprawki: wydania są sprawdzane pod kątem znanych podatności przed publikacją ([#168](https://github.com/Domktorymysli/vclu/issues/168)); dokumentacja AI o tym, przed czym chroni `VirtualThermostat` ([#147](https://github.com/Domktorymysli/vclu/issues/147)); agenci kierowani do `VirtualPresence` przy świetle na ruch.

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.9.0...v1.10.0

## v1.9.0 (2026-11-01)

### English

**Highlights:** dashboards update the moment something changes; new tiles (bars, gauge, table, energy flow, gate); room presence from many sensors; Grenton RGB colour in Apple Home.

**Before you update**
- AI agents: MCP tools refuse unknown arguments, and `vclu_logs` leaves out debug lines unless asked for `level: "debug"` ([#120](https://github.com/Domktorymysli/vclu/issues/120)).

**New**
- Dashboards show a change at once instead of on the next refresh, also with many pages open; `:latency()` shows the connection time ([#166](https://github.com/Domktorymysli/vclu/pull/166)).
- New dashboard tiles: bar chart of a meter per hour or day, gauge, table, energy flow (PV, grid, battery, home) ([#160](https://github.com/Domktorymysli/vclu/issues/160), [#158](https://github.com/Domktorymysli/vclu/issues/158), [#157](https://github.com/Domktorymysli/vclu/issues/157), [#163](https://github.com/Domktorymysli/vclu/issues/163)).
- Press and hold on buttons and toggles, and a gate tile with held Open and Close ([#159](https://github.com/Domktorymysli/vclu/issues/159)).
- Tiles, groups and sections can show only when a value says so (`visible`) ([#156](https://github.com/Domktorymysli/vclu/issues/156)).
- Colour temperature tile, and two white dimmers (warm and cold) as one tunable light (`lib/cct`) ([#161](https://github.com/Domktorymysli/vclu/issues/161)).
- The thermostat tile switches modes: manual, holiday, off, or modes of your own ([#162](https://github.com/Domktorymysli/vclu/issues/162)).
- `VirtualPresence`: one presence per room from motion sensors, radar, TV or a closed door, shown as occupancy in Home Assistant and Apple Home ([#154](https://github.com/Domktorymysli/vclu/issues/154)).
- A Grenton RGB light has its colour in Apple Home; the Home app reloads its accessories once, rooms and automations stay ([#60](https://github.com/Domktorymysli/vclu/issues/60)).
- The panel says when a new vCLU version is out; it sends only a random id and the version, off in Settings ([#155](https://github.com/Domktorymysli/vclu/issues/155)).
- How long metrics are kept is a setting (7 days by default); a 30-day bar chart needs 31 ([#160](https://github.com/Domktorymysli/vclu/issues/160)).

**Fixes**
- Object Manager 1.13 resets vCLU after sending a project with the Grenton cloud on in it ([#152](https://github.com/Domktorymysli/vclu/issues/152)).
- The plugins' log no longer shows a bot token or a password from a URL ([#167](https://github.com/Domktorymysli/vclu/pull/167)).
- Smaller fixes: remote access is set only in its column on the Access page ([#166](https://github.com/Domktorymysli/vclu/pull/166)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.8.0...v1.9.0

### Po polsku

**Najważniejsze:** dashboardy pokazują zmianę od razu; nowe kafle (słupki, wskaźnik, tabela, przepływ energii, brama); obecność w pokoju z wielu czujników; kolor świateł RGB Grentona w Apple Home.

**Przed aktualizacją**
- Agenci AI: narzędzia MCP odrzucają nieznane argumenty, a `vclu_logs` pomija linie debug, chyba że poprosisz o `level: "debug"` ([#120](https://github.com/Domktorymysli/vclu/issues/120)).

**Nowe**
- Dashboard pokazuje zmianę od razu, a nie przy następnym odświeżeniu, także przy wielu otwartych stronach; `:latency()` pokazuje czas połączenia ([#166](https://github.com/Domktorymysli/vclu/pull/166)).
- Nowe kafle dashboardu: słupki licznika na godzinę lub dzień, wskaźnik, tabela, przepływ energii (PV, sieć, magazyn, dom) ([#160](https://github.com/Domktorymysli/vclu/issues/160), [#158](https://github.com/Domktorymysli/vclu/issues/158), [#157](https://github.com/Domktorymysli/vclu/issues/157), [#163](https://github.com/Domktorymysli/vclu/issues/163)).
- Przytrzymanie na przyciskach i przełącznikach oraz kafel bramy z przytrzymywanym Otwórz i Zamknij ([#159](https://github.com/Domktorymysli/vclu/issues/159)).
- Kafle, grupy i sekcje mogą się pokazywać tylko wtedy, gdy pozwala na to wartość (`visible`) ([#156](https://github.com/Domktorymysli/vclu/issues/156)).
- Kafel temperatury barwowej i dwa ściemniacze bieli (ciepła i zimna) jako jedno światło z regulacją barwy (`lib/cct`) ([#161](https://github.com/Domktorymysli/vclu/issues/161)).
- Kafel termostatu przełącza tryby: ręczny, urlop, wyłączony albo własne tryby ([#162](https://github.com/Domktorymysli/vclu/issues/162)).
- `VirtualPresence`: jedna obecność w pokoju z czujek ruchu, radaru, telewizora albo zamkniętych drzwi, widoczna jako obecność w Home Assistant i Apple Home ([#154](https://github.com/Domktorymysli/vclu/issues/154)).
- Światło RGB Grentona ma kolor w Apple Home; aplikacja Dom raz przeładuje akcesoria, pokoje i automatyzacje zostają ([#60](https://github.com/Domktorymysli/vclu/issues/60)).
- Panel mówi, kiedy wyszła nowa wersja vCLU; wysyła tylko losowy identyfikator i wersję, wyłączysz to w Ustawieniach ([#155](https://github.com/Domktorymysli/vclu/issues/155)).
- Czas przechowywania metryk jest ustawieniem (domyślnie 7 dni); słupki z 30 dni potrzebują 31 ([#160](https://github.com/Domktorymysli/vclu/issues/160)).

**Poprawki**
- Object Manager 1.13 resetuje vCLU po wysłaniu projektu z włączoną chmurą Grentona ([#152](https://github.com/Domktorymysli/vclu/issues/152)).
- Log pluginów nie pokazuje już tokenu bota ani hasła z adresu URL ([#167](https://github.com/Domktorymysli/vclu/pull/167)).
- Drobne poprawki: dostęp zdalny ustawiasz tylko w jego kolumnie na stronie Dostęp ([#166](https://github.com/Domktorymysli/vclu/pull/166)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.8.0...v1.9.0

## v1.8.0 (2026-10-28)

### English

**Highlights:** a virtual thermostat for any sensor and any on/off output; adding vCLU in Object Manager 1.13 works.

**Before you update**
- An access profile of your own named `no-access` is renamed to `no-access-user`; the integrations and bots using it follow it ([#39](https://github.com/Domktorymysli/vclu/issues/39)).

**New**
- Virtual thermostat: keeps a room at its set point with any sensor and any on/off output, and shows up like a Grenton thermostat ([#63](https://github.com/Domktorymysli/vclu/issues/63)).
- Remote access has its own access profile, closed by default; choose what it may see on the Access page ([#39](https://github.com/Domktorymysli/vclu/issues/39)).

**Fixes**
- Object Manager 1.13 adds a vCLU found by discovery; when the project's IP range or an old CLU entry is in the way, the log says what to change ([#149](https://github.com/Domktorymysli/vclu/issues/149)).
- The setup wizard restarts vCLU when it finishes; before, vCLU ran without its keys until restarted by hand ([#149](https://github.com/Domktorymysli/vclu/issues/149)).
- Two settings saved at the same time no longer overwrite each other ([#6](https://github.com/Domktorymysli/vclu/issues/6)).
- A thermostat on a CLU with an unusual firmware answer shows its temperatures again ([#130](https://github.com/Domktorymysli/vclu/issues/130)).
- Home Assistant sees vCLU right after start with the embedded broker ([#131](https://github.com/Domktorymysli/vclu/issues/131)).
- Smaller fixes: one backup per click ([#102](https://github.com/Domktorymysli/vclu/issues/102)); calendar and forecast follow the house's time zone ([#129](https://github.com/Domktorymysli/vclu/issues/129)); saving the password keeps the API key ([#137](https://github.com/Domktorymysli/vclu/pull/137)); safer plugin names from repositories ([#134](https://github.com/Domktorymysli/vclu/pull/134)); no false promote warning for `optional()` ([#132](https://github.com/Domktorymysli/vclu/issues/132)).

Full list: https://github.com/Domktorymysli/vclu/compare/v1.7.0...v1.8.0

### Po polsku

**Najważniejsze:** wirtualny termostat z dowolnym czujnikiem i dowolnym wyjściem wł./wył.; dodawanie vCLU w Object Managerze 1.13 działa.

**Przed aktualizacją**
- Twój własny profil dostępu o nazwie `no-access` zmieni nazwę na `no-access-user`; integracje i boty, które go używały, przejdą razem z nim ([#39](https://github.com/Domktorymysli/vclu/issues/39)).

**Nowe**
- Wirtualny termostat: trzyma temperaturę w pokoju z dowolnym czujnikiem i dowolnym wyjściem wł./wył., widoczny jak termostat Grentona ([#63](https://github.com/Domktorymysli/vclu/issues/63)).
- Dostęp zdalny ma własny profil dostępu, domyślnie zamknięty; co może widzieć, wybierasz na stronie Dostęp ([#39](https://github.com/Domktorymysli/vclu/issues/39)).

**Poprawki**
- Object Manager 1.13 dodaje vCLU znalezione przez discovery; gdy przeszkadza zakres IP projektu albo stary wpis CLU, log mówi, co zmienić ([#149](https://github.com/Domktorymysli/vclu/issues/149)).
- Kreator konfiguracji restartuje vCLU na koniec; wcześniej vCLU działał bez kluczy, dopóki ktoś go nie zrestartował ([#149](https://github.com/Domktorymysli/vclu/issues/149)).
- Dwa ustawienia zapisane w tej samej chwili już się nie nadpisują ([#6](https://github.com/Domktorymysli/vclu/issues/6)).
- Termostat na CLU z nietypową odpowiedzią o firmware znowu pokazuje temperatury ([#130](https://github.com/Domktorymysli/vclu/issues/130)).
- Home Assistant widzi vCLU zaraz po starcie z wbudowanym brokerem ([#131](https://github.com/Domktorymysli/vclu/issues/131)).
- Drobne poprawki: jeden backup na jedno kliknięcie ([#102](https://github.com/Domktorymysli/vclu/issues/102)); kalendarz i prognoza w strefie czasowej domu ([#129](https://github.com/Domktorymysli/vclu/issues/129)); zmiana hasła nie kasuje klucza API ([#137](https://github.com/Domktorymysli/vclu/pull/137)); bezpieczniejsze nazwy pluginów z repozytoriów ([#134](https://github.com/Domktorymysli/vclu/pull/134)); bez fałszywego ostrzeżenia promote dla `optional()` ([#132](https://github.com/Domktorymysli/vclu/issues/132)).

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.7.0...v1.8.0

## v1.7.0 (2026-10-25)

### English

**Highlights:** a house calendar; a new look and new dashboard tiles (rooms, thermostat, forecast, player); plugin updates from the panel that actually update.

**Before you update**
- Dashboards got a new tile look: a `custom.css` written for v1.6.0 may no longer apply, and a toggle in the header bar now switches on tap ([#91](https://github.com/Domktorymysli/vclu/issues/91)).
- Widget ids starting with `area:`, `_group_` or `_section_` are reserved; rename them if a module uses them ([#92](https://github.com/Domktorymysli/vclu/issues/92)).
- Smart Panel: `Panel.floor()` lists only objects exposed with that `floor` ([#92](https://github.com/Domktorymysli/vclu/issues/92)).
- Hundreds of objects on one CLU's Sync list: set the batch size to 28 in Grenton settings ([#109](https://github.com/Domktorymysli/vclu/pull/109)).

**New**
- House calendar: events, reminders, holidays, sunrise/sunset and schedules in modules, and a calendar on dashboards ([#76](https://github.com/Domktorymysli/vclu/issues/76)).
- New tile look: an icon in a coloured circle, the name and the state; a tap anywhere on a tile switches it ([#91](https://github.com/Domktorymysli/vclu/issues/91)).
- Rooms: `section:area` and room tiles fill themselves with what `expose()` put in a room, no list to keep ([#92](https://github.com/Domktorymysli/vclu/issues/92), [#94](https://github.com/Domktorymysli/vclu/issues/94)).
- Grenton thermostat: a dashboard tile with + and −, read-only or locked when you want, and a climate entity in Home Assistant ([#64](https://github.com/Domktorymysli/vclu/issues/64), [#61](https://github.com/Domktorymysli/vclu/issues/61)).
- More tiles: weather forecast, media player (MusicCast), a group of covers with slats, small chips in the header ([#68](https://github.com/Domktorymysli/vclu/issues/68)).
- Wall tablets: a dashboard can fill the whole screen and be added to the home screen as an app ([#99](https://github.com/Domktorymysli/vclu/issues/99)).
- A Tasmota switch, dimmer or sensor is one line in a module ([#65](https://github.com/Domktorymysli/vclu/issues/65)).
- In modules: `_:value(path)` reads a value or gives nil, `optional(name)` loads a module that may be missing, `ExposedObjects:list()` lists exposed objects ([#82](https://github.com/Domktorymysli/vclu/issues/82), [#40](https://github.com/Domktorymysli/vclu/issues/40)).
- A status tile rounds its number: `{ decimals = 1 }` shows "21,4 °C" ([#118](https://github.com/Domktorymysli/vclu/pull/118)).
- For agents (MCP): 60 promotes an hour instead of 10, and they can read the house calendar ([#123](https://github.com/Domktorymysli/vclu/pull/123), [#76](https://github.com/Domktorymysli/vclu/issues/76)).

**Fixes**
- Updating a plugin from the panel brings its new code, not only the new version number ([#112](https://github.com/Domktorymysli/vclu/issues/112)).
- Picking a colour on a dashboard works again ([#116](https://github.com/Domktorymysli/vclu/pull/116)).
- Sync subscribes every object on the Sync list, not 64 per CLU, and up to 28 at a time; thanks @kpucynski ([#109](https://github.com/Domktorymysli/vclu/pull/109)).
- Thermostats on CLU firmware 4.x are read every 30 s instead of subscribed ([#67](https://github.com/Domktorymysli/vclu/issues/67)).
- Object Manager is told when vCLU's TFTP server cannot start, instead of sending a project into nothing ([#53](https://github.com/Domktorymysli/vclu/issues/53)).
- Smaller fixes: Lua editor completions are back; a quote in an MQTT password or a name no longer breaks vCLU; `_:byTag(...):expose()` works; errors point at the module's line; vCLU version in the sidebar.

Full list: https://github.com/Domktorymysli/vclu/compare/v1.6.0...v1.7.0

### Po polsku

**Najważniejsze:** kalendarz domu; nowy wygląd i nowe kafle dashboardów (pokoje, termostat, prognoza, odtwarzacz); aktualizacja pluginu z panelu naprawdę go aktualizuje.

**Przed aktualizacją**
- Dashboardy mają nowy wygląd kafli: `custom.css` pisany pod v1.6.0 może przestać działać, a przełącznik w pasku nagłówka przełącza po dotknięciu ([#91](https://github.com/Domktorymysli/vclu/issues/91)).
- Id widżetów zaczynające się od `area:`, `_group_` albo `_section_` są zarezerwowane; zmień je, jeśli moduł ich używa ([#92](https://github.com/Domktorymysli/vclu/issues/92)).
- Smart Panel: `Panel.floor()` pokazuje tylko obiekty wystawione z tym `floor` ([#92](https://github.com/Domktorymysli/vclu/issues/92)).
- Setki obiektów na liście Sync jednego CLU: ustaw w ustawieniach Grentona rozmiar paczki 28 ([#109](https://github.com/Domktorymysli/vclu/pull/109)).

**Nowe**
- Kalendarz domu: wydarzenia, przypomnienia, święta, wschód i zachód słońca oraz harmonogramy w modułach, a na dashboardzie kalendarz ([#76](https://github.com/Domktorymysli/vclu/issues/76)).
- Nowy wygląd kafli: ikona w kolorowym kółku, nazwa i stan; dotknięcie w dowolnym miejscu kafla przełącza ([#91](https://github.com/Domktorymysli/vclu/issues/91)).
- Pokoje: `section:area` i kafle pokoi same pokazują to, co `expose()` przypisało do pokoju, bez osobnej listy ([#92](https://github.com/Domktorymysli/vclu/issues/92), [#94](https://github.com/Domktorymysli/vclu/issues/94)).
- Termostat Grentona: kafel na dashboardzie z + i −, tylko do odczytu albo blokowany na żądanie, oraz encja climate w Home Assistant ([#64](https://github.com/Domktorymysli/vclu/issues/64), [#61](https://github.com/Domktorymysli/vclu/issues/61)).
- Nowe kafle: prognoza pogody, odtwarzacz (MusicCast), grupa rolet z lamelami, małe znaczniki w nagłówku ([#68](https://github.com/Domktorymysli/vclu/issues/68)).
- Tablety na ścianie: dashboard może zająć cały ekran i dać się dodać do ekranu głównego jako aplikacja ([#99](https://github.com/Domktorymysli/vclu/issues/99)).
- Przełącznik, ściemniacz albo czujnik z Tasmotą to jedna linia w module ([#65](https://github.com/Domktorymysli/vclu/issues/65)).
- W modułach: `_:value(path)` czyta wartość albo daje nil, `optional(name)` ładuje moduł, którego może nie być, `ExposedObjects:list()` wypisuje wystawione obiekty ([#82](https://github.com/Domktorymysli/vclu/issues/82), [#40](https://github.com/Domktorymysli/vclu/issues/40)).
- Kafel statusu zaokrągla liczbę: `{ decimals = 1 }` pokazuje „21,4 °C” ([#118](https://github.com/Domktorymysli/vclu/pull/118)).
- Dla agentów (MCP): 60 wdrożeń na godzinę zamiast 10 i podgląd kalendarza domu ([#123](https://github.com/Domktorymysli/vclu/pull/123), [#76](https://github.com/Domktorymysli/vclu/issues/76)).

**Poprawki**
- Aktualizacja pluginu z panelu pobiera jego nowy kod, a nie zmienia tylko numer wersji ([#112](https://github.com/Domktorymysli/vclu/issues/112)).
- Wybór koloru na dashboardzie znowu działa ([#116](https://github.com/Domktorymysli/vclu/pull/116)).
- Synchronizacja subskrybuje każdy obiekt z listy Sync, a nie 64 na CLU, i do 28 naraz; dzięki @kpucynski ([#109](https://github.com/Domktorymysli/vclu/pull/109)).
- Termostaty na CLU z firmware 4.x są odczytywane co 30 s zamiast subskrybowane ([#67](https://github.com/Domktorymysli/vclu/issues/67)).
- Object Manager dowiaduje się, że serwer TFTP vCLU nie wystartował, zamiast wysyłać projekt w próżnię ([#53](https://github.com/Domktorymysli/vclu/issues/53)).
- Drobne poprawki: wróciły podpowiedzi w edytorze Lua; cudzysłów w haśle MQTT albo w nazwie już nic nie psuje; `_:byTag(...):expose()` działa; błędy wskazują linię modułu; wersja vCLU w panelu bocznym.

Pełna lista: https://github.com/Domktorymysli/vclu/compare/v1.6.0...v1.7.0

## v1.6.0 (2026-10-19)

### Grenton

- **The channels of an LED RGBW module are lights** - the OM import did not know `LED_CHANNEL` (class 49, four per LED RGBW 2.0 module), so a strip driven per channel had nothing in vCLU. Each channel is now a `RemoteLedChannel`: a dimmer on vCLU's 0..1 scale (`setBrightness`, `switchOn`, `switchOff`, `toggle`, `dim`), converted from and to the module's 0..255; Home Assistant gets it as a dimmable light, `exposeRegistry()` as a dimmer (HomeKit too). Import the OM project again to get them ([#41](https://github.com/Domktorymysli/vclu/issues/41)). Not tested on Grenton LED hardware.
- **A diagnostic pack import names the CLU that failed** - an error showed the path inside the zip (`CLU511000000/om.lua: could not extract serial number from CLU ID`), while the imported CLUs are listed by name. Errors and the skipped vCLU now read `Alarm (CLU511000000): …`, with the name taken from the Object Manager project in the pack (the bare ID when the pack has none). A CLU whose `om.lua` Object Manager left empty, as it does for a CLU it could not read, is reported as empty instead of as a bad serial number ([#58](https://github.com/Domktorymysli/vclu/issues/58)).
- **vCLU can run a Grenton Smart Panel** - the OM import now creates the panel (`RemotePanel`, class 29) and its buttons (`RemotePanelButton`, class 30, attached to the panel by index). In Object Manager every panel event calls `click("<panel name>", "btn1")` (also `btn1:long`, `btn1:hold`, `swipe:up`, `proximity`, `wake`), and a module describes the screens with `require("lib/panel")`: a menu that edits values in place (`:toggle`, `:number` with `min`/`max`, `:choice`, `:action` with `confirm`), pages for a value, an on/off object, a thermostat and an hourly bar chart of a value's history (`Panel.chart`, opened from a menu value row), the last changes of an object with their times (`Panel.history`), a page where each corner is one button (`Panel.corners`, e.g. home with a room's lights and a Menu corner), an idle screen with time and values, a cleaning lock with a countdown, `panel:notify()`, and page types of your own (`Panel.register`). The four corner buttons mean the same on every page: up and down on the left, back top right (`<`) and OK bottom right (`>`); their LEDs show which ones work. A menu leaves out a submenu with no rows, and a row given a registry path (`:toggle("Swiatlo", "CLU221000290.DOU4157")`) is left out when the object is missing, so a module can list rooms whose objects may be missing. Helpers for a module: `Panel.new("PAN1085")` takes the panel from the import by id and restores `click()` (Object Manager's user.lua hides it with an empty one), `Panel.menu(name, { submenus })`, `:dimmer(label, obj)`, a format table (`{ [0] = "closed", [1] = "open" }`), and `Panel.chart`/`Panel.history` give no page for an object without history. Ready widgets: `menu:add(label, obj)` picks the row by what the device is (its `expose()` type, else its Grenton type): a switch or light switches, a dimmer edits its brightness, a cover opens a page where up opens, down closes and OK stops, a temperature opens its chart, a binary sensor its history; `menu:gate(label, obj, { open = 0 })` shows a gate open or closed with its history; and `Panel.area("Salon")` is a menu of what `expose()` put in that area, named as in Home Assistant and HomeKit (lights, dimmers, covers, temperature and humidity; switches such as pumps or door openers only when asked for). `Panel.floor("Parter")` lists the areas exposed with `floor = "Parter"`, in an order and with titles you give. As with `homekit` and `mqtt`, `expose(..., { panel = false })` keeps an object off the panels and `panel = true` puts it on whatever its kind. Corners take a path and act by device (a cover opens or closes), and `clock = true` draws the time. A CLU's thermostats (class 18) are imported as `RemoteThermostat` (temperature at its sensor as the value, `getTarget()`, `getSetpoint()`, `setSetpoint()`, state and mode), in the registry for the Sync list but not exposed to Home Assistant or HomeKit (an object with no expose type is now left out of the automatic exposure instead of becoming a switch; `expose()` without a type refuses it); `menu:thermostat(label, obj, { readonly = true })` shows one on a panel, and without `readonly` `+` and `-` write its set point in manual mode (in holiday or auto mode the page only shows). Thermostats on CLU firmware 197 and 1f5 (Thermostat v1) have no current temperature. A value set from a panel stays on the screen until the device reports it (or reports anything else, e.g. a clamped value; at most `Panel.HOLD_S`, 90 s), so a device that reads back the old value for a while (a recuperator over HTTP) does not look unchanged. Long labels are cut before their value. The texts the library draws itself are English and set in `Panel.strings`; `Panel.lang("pl")` switches them to Polish. Frames go out in short spaced messages, each one expression (a Smart Panel runs nothing of a message with two statements), and a frame without an answer is sent again whole. Import the OM file again after updating. Checked on a Smart Panel WiFi (panel module fv05): menu, edits, idle screen and button events; `DrawBox` draws nothing there, so the library never fills boxes, and OnClick does not fire after a long press, so OnClick and OnLongPress are the events to wire ([#44](https://github.com/Domktorymysli/vclu/issues/44)).
- **Text sent to a CLU is quoted** - `execute()` on a remote object sent a string argument without quotes, so the CLU got a bare name (nil); `set()` did not escape quotes or newlines. Both now send a Lua string literal. `RemoteRGBLight:setRGB` quoted the colour itself and now passes it plain.

### Installation

- **The Docker image runs vCLU as a user, not as root, and reports its health** - `ghcr.io/domktorymysli/vclu` starts vCLU as `vclu` (UID/GID 1000). An entrypoint runs as root only to hand the data directory to that user (a volume written by an earlier, root image, or a host directory mounted as `/data`, which gets owner 1000:1000) and to give it access to a passed-in `/dev/gpiomem`, then drops root with `su-exec`; a step it cannot do is logged and does not stop the start. The binary has `cap_net_bind_service`, so TFTP on port 69 opens without `--cap-add` (not with `--security-opt no-new-privileges`). `HEALTHCHECK` calls `/api/health` on the `--web-port` vCLU was started with. A named volume needs nothing. **Check:** a container run with `--cap-drop ALL` (or Kubernetes `drop: [ALL]`) needs `--cap-add NET_BIND_SERVICE`, or vCLU does not start; one run with `--user` (not root) runs vCLU as that user, whose data directory must be writable by it. `docker exec` still enters as root, `docker exec -u vclu` as vCLU's user ([#3](https://github.com/Domktorymysli/vclu/issues/3)).

### AI agents (MCP)

- **Agents can write and test a Smart Panel module** - `vclu_draft_test` takes `{"click": "PAN1085", "input": "btn3"}` steps, the input a CLU sends when a panel button is pressed, and the frames the panel would get show in `clu_calls` after an `advance`; a click no panel takes fails the step. `vclu_runtime_schema` describes `lib/panel` (pages, screen, Object Manager wiring), `docs/ai/examples.md` has a panel module, and the generated `docs/ai/lua-api-reference.md` lists `lib/panel` and `RemotePanel`. The reference now names the arguments of functions documented without `@param` (e.g. `Dashboard.new(id)`) ([#44](https://github.com/Domktorymysli/vclu/issues/44)).
- **Agents are told to put code in modules** - the MCP instructions and `docs/ai/examples.md` now say: read `modules/init.lua` and follow its layout; a domain (a plugin, a device, a room) is `modules/<domain>/init.lua` with its readings, metrics and exports, and its dashboard in `modules/dashboards/` reads from that module, not from the plugin directly, so the dashboard and every export show the same values. A flat `modules/*.lua` is for a short standalone script, and must not sit next to a directory of the same name, which `require` would then never reach. Before this, an agent asked for a dashboard tended to drop a loose file in `modules/`.
- **`vclu_draft_promote` no longer warns about a module's `init.lua` that is required by its directory name** - promoting `modules/pogoda/init.lua` warned that `modules/init.lua` has no `require('pogoda/init')`, though `require("pogoda")` loads it.

### Plugins

- **A factory plugin is no longer marked "not configured"** - the plugins page showed the badge on every installed plugin without saved configuration, including factory plugins such as MusicCast, which declare none and are created from code. The badge now shows only for a plugin that asks for configuration and has none, which is also when the loader skips it (`needsConfig` in `GET /api/plugins/installed`).

### Lua runtime

- **A reload does not fire automations whose input is already in the target state** - after a Lua reload (every promote from an agent) CLU objects start without a value, and their first report reached `StateBus:watch` as a change from nothing: `StateBus:watch(path, fn, { to = 1 })` ran whenever the input already was 1. A watch now fires on the changes the history records: a first reading after a start or reload fires only when it differs from the value known before, and then `old` is that value. The very first reading of an object fires nothing. Integrations still get it; the event carries `baseline = true`. In `vclu_draft_test` a `set` step still fires, also on an object with no value yet, and so does what the automation then does to an object the scenario has not seen. Objects exposed with `history = false`, and installations with the history off, keep the old behaviour: nothing is known about them. Within 3 minutes after a reload, setting an object back to the value it had before the reload is no change either, as the history already counted it. The last value of every object is kept in `history/known.json`, so after a restart an input that last changed before the memory window (a leak sensor, a door) still fires its watch when it changed while vCLU was down. **Contract change:** code that relied on a watch firing for the first report must read the value itself after start ([#49](https://github.com/Domktorymysli/vclu/issues/49)).
- **A module directly in `modules/` runs once when `init.lua` requires it** - the loader runs every top-level file, so a file that `init.lua` also required, as the docs advised, ran twice: two objects, two watchers, two timers. The loader now skips a file already loaded by `require`, and a later `require` of a file it loaded gets the file's result. A file named like a runtime module (`Timer.lua`, `string.lua`) runs, but `require` of that name keeps the runtime module; the log says so. A file whose `require` from `init.lua` failed gets its turn in the loader and reports its own error. Drafts in `vclu_draft_test` load the same way ([#51](https://github.com/Domktorymysli/vclu/issues/51)).

### Home Assistant

- **A Grenton RGB light has its colour in Home Assistant** - an LEDRGB from the OM import was announced as a plain dimmable light: no colour picker, and a colour set in Grenton never reached HA (the colour discovery lived only in the endpoint that froze entities, removed in #50). It is now a colour light (`schema: json`): the colour (feature 6 RGB) is subscribed next to the value and reported in the state, and one JSON command sets state, brightness and colour. An LEDRGB on an LED RGBW 2.0 module (module type 0x18 or 0x1d in om.lua; the import marks it with `_hasWhite`) gets `rgbw`: its white (feature 15) is subscribed and reported, and `color.w` goes to `setWhite`. Import the OM project again for the white; HA picks the colour up on the next start or `POST /api/ha/discovery/publish`. HA keeps an MQTT light's schema from when it created the entity and refuses a config in the other one, so a light HA already had as a plain light is removed and announced again once (the schema announced last is kept in the KV store, `ha-discovery`); names and areas set in HA for that entity are lost. The CLU reports the colour it outputs, scaled by the value, and SetRGBvalue sets the value from the colour: vCLU divides a reported colour by the value, keeps the colour when the light is off, and sends a colour scaled by the brightness, so setting one keeps the brightness. Checked on an LED RGBW DIN fv01 (colour and brightness; not the white and the channels) ([#41](https://github.com/Domktorymysli/vclu/issues/41)).
- **A dashboard colour widget drives a Grenton RGB light** - `section:color(id, label, icon, light)` takes a `RemoteRGBLight` in place of the functions: switch, colour presets, any colour from the system picker, brightness, and white on an LED RGBW module. Reads come from what the light keeps, so a dashboard poll does not query the CLU. Given functions, the widget shows white when they include `getWhite` and `setWhite` (0..100). The widget is more compact, and while the light is on its icon, switch and sliders take the light's colour ([#41](https://github.com/Domktorymysli/vclu/issues/41)).
- **Dashboard sliders send the value they were moved to** - a slider sent its position a moment after the last move, read at that moment: a poll in between (on a phone a dragged slider has no focus) put the old value back and that was sent, and reloading the page in that time lost the move. The value is now taken when moved and sent at once when the slider is let go; a poll leaves a slider alone until its value is sent. Applies to every slider (slider, cover, dimmer, colour).
- **`POST /api/ha/discovery/publish` no longer freezes entities** - it published discovery built from the OM files with state topics nobody updates since CLU objects are exposed automatically, so entities stopped following their objects until the next reload. It now republishes the runtime's own discovery (as on start, access control applied) and answers with the number of exposed objects, 409 when the Home Assistant integration is off, or 503 when the MQTT client is not connected (it used to answer 200 and publish nothing) ([#50](https://github.com/Domktorymysli/vclu/issues/50)).

## v1.5.0 (2026-10-16)

### Lua runtime

- **A cover's position counts 0 = closed .. 100 = open, as in Grenton, Home Assistant and HomeKit** - vCLU counted the other way (0 = open), so a blind at 30 % on the dashboard was at 70 % in the Grenton app, and every integration converted. `VirtualCover` and `RemoteCover` now use Grenton's scale: `getPosition()`, `setPosition()`, the value, `onChange`, history and the dashboard slider; `open()` sets 100, `close()` 0. The conversions in Home Assistant and HomeKit are gone, so for these two classes nothing changes there. A dashboard cover whose roller has not reported a position shows `--` instead of 0. **Contract change:** a module that reads or sets a position must swap it (`100 - p`); an own object exposed as `cover` must count 0 = closed; a `VirtualCover` without `initial` now starts closed (0); a `VirtualCover` kept with `persist` and positions in history or exported metrics from before the update are on the old scale. Not tested on Grenton roller hardware.

### Grenton

- **An RGB(W) LED switches on and off, and dims** - `RemoteRGBLight` (LEDRGB, class 9) inherited the dimmer's method numbers, which mean something else on a LED: `switchOn()` sent SetSaturation (the colour turned white), `switchOff()` SetRedValue (the red channel went dark), `toggle()` SetHue, `dim()` SetValue, and `setValue`/`setBrightness` wrote the read-only Value, so nothing changed. They now send SwitchOn 9, SwitchOff 10, Switch 11, HoldValue 7 and SetValue (execute 0, with an optional ramp), as listed in Object Manager's device definitions. New `getWhite()`/`setWhite(0..255, ramp)` for the white channel of an RGBW module. Not tested on Grenton LED hardware.
- **A dimmer's `setValue` with a ramp sets the value** - `setValue(v, ramp)` sent execute 0, which on a dimmer is Hold (dimming while a button is held), not SetValue. A dimmer has no SetValue with a ramp, so the ramp is written to its RampTime (feature 1) and the value with `set(0)`; the RampTime stays for later changes. Not tested on Grenton dimmer hardware.
- **Brightness is rounded, not cut** - `getBrightness()` and the brightness sent to Home Assistant turned 0.29 into 28 %. `getBrightness()` returns nil until the dimmer reports, instead of an error.

### Home Assistant

- **A cover published with `expose()` moves, and runs the right way** - a position from Home Assistant was written to the object's feature 0, which on a Grenton roller is its read-only state, so the slider moved nothing; OPEN and CLOSE were sent the same way, and the position went to HA unconverted (vCLU counts 0 = open, HA 0 = closed). Commands now call the object's own `setPosition`, `open`, `close` and `stop` (`setValue` only for objects without them), positions are converted both ways, discovery announces `position_open: 100` / `position_closed: 0`, and the state is `open` whenever the cover is not fully closed. A roller without a position (class 11, or a proxy not regenerated) gets no position slider in HA, a position sent to it is refused (it would call a method class 11 does not have), a position retained by older versions is cleared. A Grenton roller's movement is shown as `opening`/`closing` while it moves (also when only the movement changed, e.g. a stop at the same position), and a roller without a position reports `stopped` when it stops. **Contract change:** the position on `vclu/exposed/.../cover/.../position` is now on HA's scale; a Home Assistant automation that compensated for the inverted position needs changing ([#36](https://github.com/Domktorymysli/vclu/issues/36), thanks to Dawkaxxl for the logs). Not tested on Grenton roller hardware.
- **`open()` and `close()` of a Grenton roller with a position go to `SetPosition`** - they sent MoveUp/MoveDown, which stop a roller that is moving (Object Manager's device definitions), so a second OPEN from Home Assistant, HomeKit or Lua stopped the roller halfway. With a position and no time they now send SetPosition 100 % / 0 %; with a time (`open(5000)`) or without a position MoveUp/MoveDown stay. Not tested on Grenton roller hardware.
- **HomeKit opens and closes a Grenton roller without a position** - the Home app's slider and tap sent SetPosition, which a roller without a position (class 11) does not have, so it did not move. Such a roller now opens at a target of 50 % or more and closes below. A roller from a proxy generated before v1.4.0 counts as one without a position too: import the OM project again to get its position back. Not tested on Grenton roller hardware.
- **An RGB LED from the OM import can be controlled** - it is announced with `schema: json`, so Home Assistant sends one JSON command (`{"state":"ON","brightness":40,"color":{...}}`), which was refused as an unknown payload. The command is now read: OFF, brightness, an `rgb` or `hs` colour, ON. The state no longer reports a made-up white colour. ON/OFF for lights call the object's `switchOn`/`switchOff`.

## v1.4.0 (2026-10-15)

### Installation

- **`deploy/update.sh` updates an installation** - running the installer again reset the web port to 8080 and rewrote the service without a backup. The updater reads the install and data directories and the port from the systemd service, does nothing when that version is installed (`--force` to reinstall, `--version` to pick one), stops vCLU and packs the program, web files, runtime, service file and the configuration from the data directory (Lua, plugins, KV, HomeKit pairing; not history, metrics or backups) into `<install dir>/backup-<version>-<time>.tar.gz`, readable by root only (the three newest are kept, pruned only after a good update), starts vCLU again if packing fails, and prints how to restore it if the install fails. A stopped service with the target version installed is installed again rather than reported up to date. Without `curl`, `tar` or `gzip` it stops before changing anything and says how to install them. It stops when the service file was edited, since the installer rewrites it (`--force` to go on; keep changes in `systemctl edit vclu`). Data is not touched except the bundled AI docs, as by the installer.

### Dashboards

- **A status tile's colour can follow its value** - `color` on `:status()` (section or header) can be a function, e.g. `function() if smsLeft < 20 then return 'danger' end end`. It is read on every poll: an open page recolours the tile (in the header, its icon) without a reload and drops the colour when the function returns nil. An error in the function leaves the value shown, drops the colour and is logged once per tile. A string `color` works as before ([#8](https://github.com/Domktorymysli/vclu/issues/8)).

### Lua runtime

- **A `VirtualNumber` with a fractional step stores the value on the step** - snapping to `step = 0.1` left binary noise, so 53.9 was stored and published as 53.900000000000006 to Home Assistant, HomeKit, MQTT and history. The snapped value is rounded to the step's decimals (#9, thanks @wzd8888).
- **EventBus warns when callbacks for one event pile up** - code that calls `EventBus:on` in a timer or on every re-create without `off` adds callbacks for ever and every `emit` runs them all. At 100 callbacks for one event name `on` logs a warning with the name and the count, and again at 200, 400...; the callbacks are still added ([#7](https://github.com/Domktorymysli/vclu/issues/7)).
- **`expose()` warns about an object whose `onChange` returns no unsubscribe function** - `unexpose()` calls that function to remove its callback; without it the callback stayed registered and kept running, silently. The log now shows one warning with the object's path. Plugin sensors and controls (`plugin:sensor`, `plugin:control`) now return one too, so `unexpose()` removes their callback ([#5](https://github.com/Domktorymysli/vclu/issues/5)).

### Plugins and HTTP

- **Plugins see the request error in `resp.err`** - the plugin docs describe `resp = { status, body, headers, json, err, errCode }` and plugins check `if resp.err then`, but the runtime only passed the error as the callback's second argument, so `resp.err` was always nil: a refused connection reached plugins as a parse error and SolaX logged `HTTP 0`. `resp.err` now carries the same text as the second argument ([vclu-plugins#3](https://github.com/Domktorymysli/vclu-plugins/issues/3)).
- **A poller warns when `done()` gets a string and has no `onData`** - `done("message")` is data to the poller, so the tick counts as a success and `onError` never runs. The poller logs one warning pointing to `done(nil, err)`; behaviour is unchanged.

- **Concurrent HTTP requests from Lua no longer lose each other's responses** - plugins (`PluginHelpers.httpRequest`), HTTP clients (`HTTP:async*`) and Grenton `HTTPRequest` objects took completed requests from one shared queue and dropped the ones that were not theirs, so with several plugins polling at once some timed out at random or got `HTTP 0`. Each request now collects its own response. Two requests from one plugin in the same second no longer share an id (one of them used to get the other's response), an HTTP client reports the real transport error instead of `HTTP 0`, and responses nobody collects are dropped after 5 minutes ([#19](https://github.com/Domktorymysli/vclu/issues/19)).

### Grenton

- **A state change whose report was lost shows up within 30 s** - a CLU reports a change with one UDP packet and no retry; when it was lost, vCLU kept the old state until another object in the same subscription changed (a light switched off from the myGrenton app stayed on in the dashboard). The CLU answers every subscription renewal (every 30 s) with the current values, and vCLU threw that answer away; it now applies it like a report ([#29](https://github.com/Domktorymysli/vclu/issues/29)).
- **A roller reports its position** - vCLU subscribed every object to feature 0, for a roller its movement (0 stopped, 1 up, 2 down), so Home Assistant showed 0-2 % and a stopped roller as closed, and HomeKit showed no position. A `ROLLER_SHUTTER` (class 24) is now subscribed to feature 7 `Position` as well; the position is the roller's value and its movement is read with `getState()`. Home Assistant gets the position with open/closed derived from it. Import the OM file again (or `POST /api/om/regenerate`) after updating: only a regenerated proxy marks a roller as having a position, an older one keeps the old behaviour. The first firmware of the 2.0 roller modules (fv01) has no position and om.lua does not tell it apart; set `_hasPosition = false` on such a roller.
- **A roller's position runs the right way** - Grenton counts 0 % = closed .. 100 % = open (feature 7 and `SetPosition`, Object Manager's device definitions), vCLU 0 = open .. 100 = closed. `RemoteCover` passed the value unchanged, so `setPosition(30)` (30 % closed) left the roller 30 % open, from Lua, HomeKit and Home Assistant alike. It now converts both ways. Not tested on Grenton roller hardware.
- **Contract change:** the value (`_lastState`, `onChange`, history) of a `RemoteCover` with a position is that position, 0 = open .. 100 = closed, not its movement; `getState()` still returns the movement and `getPosition()` the position. A roller without a position (class 11, or a proxy not regenerated) keeps its movement as the value and `getPosition()` returns nil.

### Web

- **After updating a plugin, the plugins page no longer shows it as unconfigured** - Install/Update stored the plugin under its short id while the page keys installed plugins by full id (`@vclu/...`), so the Installed tab showed a second entry with version `?`, "not configured" and an empty config form until a reload. Install and update now answer with `fullId` and `version`; the page updates the entry under the full id, keeping its configuration and enabled state, and matches installed plugins to the catalog by full id, so the description and the update button appear on the Installed tab ([#31](https://github.com/Domktorymysli/vclu/issues/31)).

### Home Assistant

- **A dimmer published from the OM import follows the scale it announces** - the registry `light` handler looked for the subpath `brightness/set` while the topic parser already strips the trailing `/set`, so a brightness command was refused as an "unknown payload" and the dimmer never moved. It also passed Home Assistant's 0..100 value straight to an object whose value is 0..1. A brightness command now uses the same path as `expose()`: 0..100 in, 0..1 out, clamped to the range, through `setBrightness` when the object has it ([#1](https://github.com/Domktorymysli/vclu/issues/1)).
- **A roller published from the OM import moves to the position set in Home Assistant** - the registry `cover` handler looked for the subpath `position/set` while the topic parser already strips the trailing `/set`, so a position command was refused as an "unknown payload". It also looked for `SetPosition`/`Open`/`Close`/`Stop` while a Grenton roller has them in lower case. A position now goes through `setPosition`, clamped to 0..100 and rounded, and OPEN/CLOSE/STOP through `open`/`close`/`stop` ([#25](https://github.com/Domktorymysli/vclu/issues/25)).

### MQTT

- **`MQTT:destroy()` releases a client, and `MQTT:new(id)` with an id in use no longer leaves the old one half alive** - `new` overwrote the registry entry while the old client stayed connected and subscribed, and `disconnect()` kept its subscriptions and handlers, so a module or plugin that re-created its client leaked connections. `destroy()` unsubscribes on the broker, disconnects, clears subscriptions and event handlers and removes the client from Lua and Go; `new(id)` with an id in use destroys the old client first and logs a warning with the id. Messages and connection events still arriving from the old client are dropped instead of reaching the new one. The built-in client (global `MQTT`, used by the Home Assistant integration) cannot be destroyed or re-created. A Lua reload starts with an empty registry, so it does not trigger the warning ([#4](https://github.com/Domktorymysli/vclu/issues/4)).

## v1.3.0 (2026-10-10)

### HomeKit

- **The bridge is no longer empty after a restart** - since 2026-03-27 it started before user.lua, modules and `exposeRegistry()` ran, so it came up with 0 accessories after every restart of vCLU and stayed that way until a manual restart on the HomeKit page; a Lua reload did not update it either. It now starts after the first load (retrying, not publishing an empty bridge, if Lua is busy), adds objects exposed by a reload and applies access changes. An object leaves the bridge only when it is hidden for HomeKit or on an explicit restart on the HomeKit page: a module that fails to load or a read in the middle of a reload no longer removes accessories, and a failed read keeps the running bridge.
- **Accessories keep their ids** - ids came from Go map order, so every bridge restart shuffled them and a tile or a Home automation could end up controlling another object. Each exposed path now keeps its id in `homekit-aids.json` (back it up with `homekit-db/`), a removed object's id is never reused, and accessories are published in id order. A broken or unreadable id file is kept aside and numbering continues from 10000, so no remembered id lands on another object. The first start with this version gives every accessory a new id once: rooms and automations in the Home app need to be set again one time.
- **No more accidental switches** - types without a HomeKit counterpart (`number`, `button`, `lock`, `garage_door`, `climate`, unknown) became a writable switch, so the Home app or Siri's "turn everything off" wrote 0/1 into analog outputs and setpoints, and a gate or lock exposed as a switch skipped the unlock HomeKit asks for. They are left out of HomeKit now; `illuminance` is a light sensor and `binary_sensor` a contact sensor (1 = open).
- **Satel objects are read-only in HomeKit** - a partition or output was a switch whose write only changed the state in vCLU (the panel got no command), so Apple Home could show the alarm disarmed while it was armed.
- **Access changes apply at once** - a HomeKit write is checked against the current profile (read-only or hidden objects were still switchable until the bridge restarted), a refused, failed or paused (during a reload) write puts the tile back, a read-only scene cannot be run, a refused fan write no longer changes the speed shown, and hiding or showing an object, editing a profile or its assignment updates the bridge. Saving a profile now also applies it to Lua, Home Assistant and MQTT, which until now waited for a restart.
- **Stopping the bridge cannot freeze vCLU** - stop held a lock while waiting for the state refresh, which could be waiting for the Lua loop, which could be waiting for that lock; the accessory list is now swapped in under the lock instead of written while the Lua loop reads it.
- **One bad value cannot empty the bridge** - the list of exposed objects was hand-built JSON: a NaN or infinite reading (e.g. a Modbus counter) or a backslash or control character in a name made it unparsable and the bridge started with no accessories. It is now encoded properly; `JSON.encode` also turns infinity into `null` (gopher-lua's `math.huge` is the largest float, not infinity) and escapes every control character.
- **Outdoor temperatures below zero** - HomeKit showed 0 °C for a negative reading (the characteristic was limited to 0..100).
- **Lights switch with 1, dimmers get a slider** - "on" from the Home app wrote 100 to every light, also to Grenton outputs (DOUT) exposed as `light`, where on is 1, and to dimmers whose value is 0..1. On/off lights now get 1/0; dimmable objects (with `getBrightness`) get a Brightness slider (value 0..1 shown as 0..100 %), and on/off uses their `switchOn`/`switchOff`, which keep the last brightness.
- **Covers move the right way** - HomeKit counts 100 = open, vCLU 0 = open, and the position was passed through unchanged, so "open" closed the blind. Grenton rollers showed their movement state (0-2) as the position and a position was written with `set` instead of `setPosition`. Covers now convert the direction, read `getPosition` and write `setPosition`. A Grenton roller still shows no position in the Home app: vCLU does not receive the roller's position from the CLU yet, and its movement state is no longer shown as one. Not tested on Grenton roller hardware.
- **A slow iPhone cannot stall the Lua loop** - state changes were sent to the Home app on the Lua loop (network writes without a deadline); they are now queued and sent by a separate goroutine, keeping only the latest value per object.
- **HomeKit settings apply when saved** - the bridge restarted with the old PIN, port and name until vCLU was restarted, and turning HomeKit off did nothing. Saving now applies them and turning it off stops the bridge (turning on a bridge that was off at startup still needs a restart). A PIN that is not 8 digits or that HomeKit refuses as insecure (12345678, 00000000...) is rejected instead of being replaced by the default; a busy port or bad PIN fails the start with an error instead of a bridge that only looks running, and a bridge that failed to start keeps retrying in the background. An empty PIN or bridge name still gets the defaults (`00102003`, `vCLU Bridge`).
- An object that has not reported yet is no longer shown as off, and a Lua reload started by Object Manager pauses Home app writes like a manual reload does.
- More than 149 accessories (the HomeKit bridge limit) are logged and the newest objects left out instead of failing the pairing; objects that already have an id stay.
- **A pause of Home app writes always ends** - writes are ignored during a Lua reload; a reload that failed before its end kept them ignored until the next good reload, and an earlier reload could end a later one's pause. A pause now belongs to its reload and ends after 60 s at the latest.
- **Names changed after start reach the bridge** - Satel zone names come from the panel some seconds after start, when the bridge was already built, so HomeKit showed `satel.zone.1` until the next reload. The bridge now checks every 30 s whether names, objects or access changed and rebuilds (at most every 2 minutes; accessory ids stay), and a rename raises the configuration number so the Home app fetches the new names. Accessories already renamed in the Home app keep the name given there.
- Persisted virtual objects and MQTT JSON payloads also turn infinity into nothing/`null` (same `math.huge` mistake): an infinite value could fail every write of the shared KV namespace.

### Home Assistant

- **On/off lights have no brightness slider** - every object exposed as `light` was announced with brightness, so a Grenton output (DOUT) got a slider, "on" wrote 100 and the slider 0..100 to an output where on is 1. Brightness is now announced only for objects that have it (`getBrightness`); an on/off light writes 1/0 and refuses a brightness command, and the brightness value retained on the broker by earlier versions is cleared. MCP `get_device` reports the same per-object capabilities.
- **Dimmers get the right scale** - a dimmer's value is 0..1, but "on" from HA wrote 100 and the slider wrote 0..100, so any brightness meant full power. The slider now goes through `setBrightness` (or value/100), "on" through `switchOn` (a virtual dimmer restores its last brightness; a Grenton dimmer gets the module's own SwitchOn), "off" through `switchOff`, and the "on" HA sends right after a brightness change no longer overrides that brightness. The `dimmer` range reported to agents and the MCP tool descriptions now say 0..1. Not tested on Grenton dimmer hardware.

### Satel

- **A name given in `expose()` stays** - names read from the panel replaced the name given in `expose()` or `rename()` on every connection to the panel. A panel name now fills only objects nobody named; to name zones yourself, expose them with their path, e.g. `expose(_:get("satel.zone.1"), "sensor", { path = "satel.zone.1", name = "Motion", area = "Hall" })`.
- **A scan right after another is accepted** - a scan returned its result before marking itself finished, so a scan started right after it was refused as "already running".

### Dashboards

- **Charts on public dashboards** - charts and status sparklines read `/api/metrics/data`, which needs a login, so on a dashboard with `:auth('public')` they stayed empty. A dashboard now serves its own metrics under its own auth (`/api/dashboard/<id>/metrics`): only metrics it draws and no further back than the range it draws.
- **The PIN of a dashboard is checked** - any cookie of 64 hex characters opened a `:auth('pin')` dashboard without the PIN. The cookie now carries an expiry and a signature over the dashboard, its current PIN and the expiry (changing the PIN ends old cookies), with a random key kept in `dashboard-pin.key`; PIN tries are limited (5, then one per 6 s; behind a reverse proxy the limit is shared by everyone coming through it). A PIN given as a number (`:pin(1234)`) is accepted. Devices already unlocked ask for the PIN once more.

### Build

- **Go 1.26** - release binaries, the Docker image and CI were built with Go 1.24, which no longer gets security fixes; govulncheck reported 22 reachable issues in the standard library (HTTP/2 server, TLS, `html/template`) and in `golang.org/x/net`, `golang.org/x/text` and `quic-go`. Builds now use Go 1.26 (toolchain 1.26.9) and updated modules. One known issue remains in `go-chi/chi` v1 (open redirect in its `RedirectSlashes` middleware, no fixed version), pulled in by the HomeKit library, which does not use that middleware. Building from source needs Go 1.26.

### MCP

- **The sandbox no longer stops a draft for memory it does not keep** - to confirm a draft over the memory limit the guard runs a GC, and what the draft allocated during that GC counted as kept: under CPU load a draft churning large strings was stopped as "allocates without bound". That memory is now subtracted; past three times the limit the draft is stopped regardless.
- **`vclu_mqtt_discover` suggests code that runs** - the suggested Lua used `MQTT_CLIENT` (not defined unless `user.lua` creates it), `JSON.parse`/`JSON.stringify` (the functions are `JSON.decode`/`JSON.encode`), `VirtualSwitch()` instead of `VirtualSwitch:new(name)` and `setValue` on a binary sensor, so it failed on the first line. Snippets now use the client of the broker the device was found on (`MQTT`, or `MQTT.getInstance(id)` for another Lua client; a note for the embedded broker), follow the Tasmota pattern from the agent examples without sending a device's own report back to it, and expose Zigbee lights as switches (on/off). Zigbee2MQTT sensors get one object per known payload key (temperature, humidity, illuminance, occupancy, contact, water leak; multi-endpoint keys like `temperature_l1` are read from `property`), contact and water-leak sensors and illuminance stay out of HomeKit, where they would show up as switches. ESPHome gets a template for one sensor. Covers, locks, fans, climate, multi-endpoint switches and sensors without a known key get no snippet instead of wrong code. Each snippet is run in the Lua runtime in tests, names and IDs from the broker are quoted so they cannot change the code.
- **Agents are no longer told promote rolls back on its own** - the server instructions promised an automatic rollback that promote does not do; promote reports modules that failed to load. The never-called 15 s error-count watchdog behind that promise is removed: there is no automatic rollback by design, the agent fixes the module. A promote whose modules fail to load now records an incident (`vclu://incidents/latest`: recent logs, audit trail, the diff backup → promoted) and its result points to it; before, nothing produced incidents. The web panel no longer says incidents come from a rollback or watchdog.

## v1.2.0 (2026-10-09)

### Security

- **Access control enforced where commands execute** - readonly/hidden set on the Access page was honoured only when entities were advertised, so a device marked readonly could still be switched from HA. Commands to exposed objects now check access, authorization uses the object's real registry path (not one rebuilt from the MQTT topic; the `_G` fallback is gone), readonly from the panel remaps HA discovery to read-only components, and an unreadable `access_control.yaml` denies instead of falling back to full access.
- **Draft tests cannot start processes or write files** - `vclu_draft_test` had the full Lua `os` and `io` libraries, so a draft could run a shell command or write any file as the vCLU user during a test (the name check in validation is bypassed by building the name at runtime). In the sandbox `os.execute`, `os.exit`, `os.remove`, `os.rename`, `os.tmpname`, `os.setenv`, `io.popen`, `io.tmpfile`, `io.output(file)` and `io.open` for writing are now stubs listed in `blocked_calls`; reading files works as in production.
- **A runaway draft test cannot take vCLU down** - the sandbox runs in the vCLU process, so a draft looping over a growing table filled memory (about 15 GB in the 5 s test window on a desktop) and on a Raspberry Pi the kernel would kill vCLU, the house controller with it. A test whose heap grows by more than 256 MB (15% of RAM on smaller machines, at least 64 MB) is now stopped with `sandbox memory limit exceeded`, and `string.rep` refuses a result over a quarter of that. A single library call on already huge data (e.g. `table.concat` of hundreds of large strings) can still overshoot the limit before it is checked. Also fixed: once a draft was loaded, the test's time limit no longer reached event handlers and timers, so a `while true do end` in a handler kept a CPU core busy until vCLU restarted.
- **MCP file tools do not follow symlinks** - reading, searching, listing and deleting files, drafts, diffs, backups, promote and rollback refuse a path when it or a directory on the way is a symlink, so a link in `modules/` cannot expose or overwrite a file outside the data directory; a `modules/` directory that is itself a symlink is no longer visible to these tools (the data directory may still be one). `vclu_draft_test` accepts only draft paths (`modules/...`), and rollback rejects backup names that would restore outside `modules/`.

### Integrations

- **Modbus TCP gateway** - read RS485 devices (e.g. energy meters) through a Modbus TCP gateway; async, one transaction at a time per gateway, sockets pooled across reloads. A reply with a bogus MBAP length, a non-zero protocol id or only stale frames drops the socket, so later replies are not read shifted (previously the socket stayed desynchronised until restart).
- **Plugins without configuration load** - factory plugins driven from user modules were skipped because their config was empty; only plugins whose manifest asks for configuration are skipped now. `Plugin.get("@vclu/x")` (dot instead of colon) now raises and points to `Plugin.getPlugin`.
- **HA discovery: device_class and state_class from expose()** - so e.g. an energy meter can be exposed in a form the HA Energy dashboard accepts.
- **Satel: panel scan no longer times out** - reading ~300 device names takes over a minute on a real ETHM-1 (~275 ms per name), past the 60 s request limit, so the scan failed with `satel: scan timeout`. The limit is now 5 min and the page shows a progress bar (zones / partitions / outputs, done/total). The page now says that the alarm state is not refreshed during the scan and control commands (arm, outputs) wait until it ends (polling the panel mid-scan made the ETHM-1 stop answering). A second scan while one is queued or running is refused (HTTP 409); stopping the integration interrupts a running scan. Each scan logs a one-line summary of reply times and result codes.
- **Satel: last scan is kept** - a successful scan is saved (`satel_scan.json` in the data dir, `GET /api/satel/scan`) and shown again when the page opens, with the current configuration pre-checked, so the selection can be changed later without rescanning. Factory names (`Wyjście 12`, `Wejście 3`, `Output 12`) count as unnamed for the "Named" quick select. Manual ranges are collapsed under "Advanced" and explained as the configuration the scan selection fills in.
- **Satel: Polish letters in names** - zone/partition/output names read from the panel are decoded as Windows-1250 (as in openHAB's Satel binding); previously letters like Ł, Ż showed as `�` in the UI and in Home Assistant entity names.
- **Satel: errors name the stalled command** - a panel that stops answering now reports which command it choked on (e.g. `no response to 0xEE 0149`) instead of a bare `i/o timeout`. Data is shown only for short queries; control commands carry the user code, which never appears in errors.

### Lua runtime

- **`datetime.setTimezone(name)` / `datetime.timezone()`** - the server clock is often UTC, so automations reading `datetime.now().hour` got the wrong local time. Call `datetime.setTimezone("Europe/Warsaw")` as the first line of `modules/init.lua`; `now`, `fromTimestamp`, `parse` (strings without an offset), `format`, `add` and `diff` then work in that zone, DST included, and tables carry `tz` (e.g. `CEST`). Without the call nothing changes. The zone database is built into the binary. `os.date` stays server time.
- **`filter` for noisy sensors in `expose()`** - `expose(t, "temperature", { filter = { delta = 0.2, heartbeat = 600 } })`: a change is reported (history, HA/MQTT, HomeKit, `onChange`) only when it differs by at least `delta` from the last reported value, or after `heartbeat` seconds (checked on the next reading). `getValue()` keeps the raw value. Read-only numeric sensors only (a filter on a control would swallow commands); on plugin objects it covers history and HA, not the plugin's own `onChange`. A wrong option is rejected before the object is exposed.
- **`history = false` in `expose()`** - keeps an object's changes out of the history store (computed or technical values you do not want logged); events still reach HA/MQTT, HomeKit and watchers. `lastChange()`/`since()`/`history()` then return nothing. Can be switched with `handle:update({ history = true })`.
- **History on disk and Tools -> History and audit** - every state change is written to daily files (`data/clu/history/<UTC day>.jsonl`, in batches every 5 min and at shutdown; 90 days / 1 GB by default) and the last 24 h are read back at startup, so history and the last known values survive a restart (no more fake `0 -> value` entries after a deploy). The new page under Tools browses changes by object, origin, who (actor), text or correlation id and time range, shows memory/disk status and write errors, and edits the limits (applied live; turning history or the disk off needs a restart); writing now, clearing memory and deleting the files need a web session and a confirmation, never an API key. REST: `GET /api/history`, `/api/history/status`, `GET/PUT /api/history/settings`, `POST /api/history/flush|clear-memory|clear-disk`. `vclu_device_history` reads the same store with these filters and pages, no longer needs Dev Mode, and leaves out objects the bot may not read.
- **Virtual objects: `initial` and `persist` in every constructor** - `VirtualSwitch:new("tryb_nocny", { initial = 1, persist = true })`; `VirtualSensor`, `VirtualDimmer`, `VirtualCover`, `VirtualNumber` and `VirtualText` take the same options. With `persist` (true = the object's name, or a string key) the object starts from its last value after a reload or restart instead of `initial`; restoring is not a state change, a restored number is clamped to the current bounds and a value of another type is ignored. All persisted objects share one KV namespace (`virtual-objects`).
- **`persist(name, defaults)` - automation state that survives a reload and a restart** - `local st = persist("wiatrolap", { pauseUntil = 0 })`, then `st.pauseUntil = ...` is saved to KV (namespace `module:<name>`) a second later; pending writes are flushed before a Lua reload and at shutdown. A flat map of JSON values; replace nested tables as a whole or call `st:save()`. `st:get/set/save/toTable` are methods, so those names cannot be keys; keys must be strings and values cannot be functions; names are case-insensitive, and a second `persist()` with the same name adds its missing defaults. A corrupt saved state gives the defaults and an error in the log. Each save rewrites the namespace's KV file, at most once a second per namespace. In `vclu_draft_test` the state lives in the scenario's in-memory KV and survives a `reload` step.
- **Who changed it: `origin`, `actor`, `correlationId` on every change** - in events, history and `vclu_device_history`. Entry points set a trusted actor: MCP (`agent:<bot>`), web (`user:<login>`, `dashboard:<id>`, `service:web-api` for an API key), HomeKit (`service:homekit`), MQTT (`service:mqtt`, HA command topics `service:home-assistant`), CLU reports (`grenton`, `device:<CLU>`), Satel (`physical`, `device:satel`); modules act as `lua`/`automation:module:<file>`, plugins start as `plugin:<id>`, plain Lua is `automation:unknown`, HTTP requests to Lua endpoints `api`/`service:http`, scripts sent by a CLU `device:<CLU name>`. `StateContext.with(ctx, fn)` sets a context in Lua and timers keep the one they were created in. `StateBus:watch(path, fn, {runAs = "automation:<id>"})` makes the reaction act as that automation. `switchOn(ms)` on a CLU switch: the CLU's own switch-off at the end (from 2 s before to 15 s after) is attributed to the command, so an automation can tell its own switch-off from a person's; any other change of the light or another command in between drops that expectation. Known limits: `switchOff(ms)`, dimmers and lights with a time are not attributed this way, a GPIO button object reports as Lua, and Lua code can set any actor for itself.
- **Per-object history: `obj:lastChange()`, `obj:since()`, `obj:history(n)`** - every state change is kept in memory in Go (24 h, 10 000 per object, 50 000 in total, set in `.vclu.json` under `history`) and survives Lua reloads. It is recorded before `StateBus` listeners and watchers run, so they already see it; `obj:onChange` handlers run earlier, before the record. A first reading after startup or reload is not a change. `vclu_device_history` reads the same store. About 11 MB at the full limit.
- **`StateBus:watch(path, fn, {from, to, origin, actor})`** - calls `fn(event)` for changes of one object (path, name or `*`), also for objects created later; returns an unsubscribe function, and a failing watcher does not stop the others.
- **Commands from automations are state changes** - `switchOn()` and other optimistic updates on objects that are not exposed published nothing, and the CLU echo with the same value did not either, so such changes never reached history, HA or watchers.
- **KV returns numbers as numbers** - a whole number stored with KV came back as a string until restart.
- **`datetime.between(from, to[, at])`** - whether the local time of day is in `[from, to)`, e.g. `datetime.between("21:00", "06:00")` for a night window across midnight; `"HH:MM"` or `"HH:MM:SS"`, equal ends mean the whole day. Uses the `setTimezone` zone, so the window follows DST; the optional third argument checks a datetime table or timestamp (seconds or milliseconds) instead of now. Wall-clock semantics: on the spring DST day a window inside the skipped hour never matches, in autumn the repeated hour matches twice. The end of the day is `"00:00"`, not `"24:00"`.
- **vCLU's own CLU date/time features follow `datetime.setTimezone`** - `FEATURE_HOUR`, `FEATURE_TIME`, `FEATURE_DATE`, `FEATURE_DAY_OF_WEEK` etc. read by Grenton scripts used the server clock (UTC, 1-2 h off in Poland). Also fixed: `FEATURE_MINUTE` always returned nil, `FEATURE_DAY_OF_WEEK` was off by one (now 0 = Sunday as documented), `FEATURE_UNIX_TIME` was wrong on servers not running in UTC.
- **One `state_changed` per real change** - a `_:sync` or `setValue` on an exposed object emitted the event twice (HomeKit notified twice, history entries doubled), and `vclu_device_history` never filled `old`. All producers now go through `StateChange.publish`: one event per change, none for the same value, with `{id, path, old, value, atMs, type, origin, actor, correlationId, obj}`. History entries carry `old` (plus `new`/`time` as before). An exposed object always publishes under its expose path (a `_:sync` by registry path used to emit under both paths), an exposed CLU object now also publishes its first value after startup, and `setValue` with the current value no longer re-publishes. `setValue` on objects readable only through `getValue()`/`get(0)` publishes the state actually reached (a clamped or rejected write no longer reports the requested value); only write-only controls report the requested value. `oldValue` stays as an alias of `old`.
- **Plugin sensors and controls emit `OnChange`** - plugins call `sensor:_notify()` after updating state, but the method never existed, so `onChange` on a plugin sensor never fired and an exposed plugin control with an async setter (e.g. Salda fan speed) never reported its new value. `_notify()` now emits `OnChange(value, old)` when the value changed.
- **A failing Lua command runs once** - `Execute` and `ExecuteWithTimeout` (CLU commands, the web console, plugin loading, `vclu_exec`) retried a script that failed at runtime in up to three wrappers, repeating every side effect before the error, such as a command already sent to a CLU. The wrapper is now chosen at compile time and the script runs exactly once.
- **A cyclic table no longer crashes vCLU** - `json.encode(t)` or storing `t` in KV where `t` refers to itself overflowed the Go stack and killed the whole process; it now returns an error. Nesting over 64 levels or more than a million elements is refused the same way, and a sparse table like `{[1e9] = x}` encodes as an object instead of allocating a billion-element array.

### Core

- **`.vclu.json` is written atomically** - the config is written to a temporary file, synced and renamed over the old one, so a crash or power cut mid-write can no longer leave a truncated config.

### Web

- **Links to the OM files page work again** - links on the HomeKit, Access and Debug pages pointed to `/om-files`, a route that no longer exists (404); they now open the OM Files tab on the Grenton page.

### Build

- **Linux builds find the a/ templates** - the code asked for `MAIN.LUA`, `OM.LUA`, `USER.LUA` while git has them lowercase; macOS hid the mismatch, CI and goreleaser on Linux failed.
- **CI enforces formatting and runs the race detector** - `gofmt` check, a separate `go test -race` job, and a 5 min limit on the regular test run. A GPIO test that failed about 1 run in 8 (fixed 50 ms sleep) now waits for the event.
- **LDoc generation works again** - `task docs` failed: `Taskfile.yml` did not parse and LDoc aborted on doc comments inside a local table.
- **Release archives keep the Lua runtime tree** - archives put every runtime file flat in `runtime/`, so a fresh install from a release archive could not load its modules. The Docker image is now built for amd64 and arm64.

### Docs

- **README rewritten** from the code: real API examples, AI agents, history, integrations, measured footprint.
- **Contracts for contributors** - `CONTRIBUTING.md` lists the behaviours covered by contract tests (state changes, history, access control, sandbox, ...) and the rules for changing them.
- **Agent docs in English** - `docs/ai/examples.md` and the `house.md` template.

### MCP

- **Scenario tests in `vclu_draft_test`** - a draft can now be tested end to end without the house: time is virtual (`at` sets the start, `os.time`, `os.date`, `datetime.now` and timers follow it) and moves only on `{"advance": seconds}`; `{"set": path, "value": v}` feeds a value the way a CLU report does; `{"reload": true}` starts a fresh Lua state keeping the clock and KV; `expect_state`, `expect_clu_calls` and `expect_history` check the outcome and failures land in `errors`. Commands to CLUs are recorded in `clu_calls` (exact transport script, e.g. `DOU4992:execute(1, 60000)`) instead of vanishing. CLU objects from `imports/proxy_*.lua` now exist in the sandbox (they were missing, so `_:get("CLU….DOU…")` returned nil), and Satel zones come from the live runtime or from `fixtures`, and the `datetime` zone from the live runtime (or `timezone`); looking up an object the sandbox lacks logs a warning. Timers follow the production limits (1000 timers, 24 h max), user.lua loads before om.lua as in production, and `state_changes` are sorted by path. Logger lines appear once in `logs` (they were doubled). An error that the runtime only logs, such as a failing EventBus or StateBus handler, now fails the scenario step or injected event that caused it (it used to pass silently).
- **Sandbox has the production libraries** - `json`, `xml`, `datetime` and `color` were missing in `vclu_draft_test`, so any draft using them (e.g. `datetime.setTimezone` in `init.lua`) failed in the sandbox while working in production.
- **`vclu_grep` searches subdirectories** - the default glob matched only files one level deep, so modules in `modules/<dir>/` were never searched. `**` in a glob now spans directories (`modules/**/*.lua`).
- **Rollback restores the right file** - backup names stored `/` as `_`, so a module with `_` in its name (`modules/foo_bar.lua`) was restored to `modules/foo/bar.lua` and the broken version stayed in place while the promote reported a rollback. New backups use `~` for `/` (older ones still read as before), a rollback after a failed multi-file promote (and, in the web editor, after a failed reload) restores each file to the path it was promoted to and removes files the promote created, rollback failures are reported instead of ignored, promote writes the module atomically (a failed write, e.g. a full SD card, keeps the old version instead of a truncated file), and two promotes of one file within a second no longer share a backup.
- **Draft pipeline reports failures** - sandbox `package.path` mirrors production; module load results are reported per module on reload/promote; promote separates failures it caused from pre-existing ones; `vclu_logs` gains a level filter.

## v1.1.0 (2026-10-04)

### API

- **OpenAPI/Swagger documentation** - 60 core REST endpoints annotated with swaggo (`system`, `settings`, `satel`, `grenton`, `mqtt`, `homekit`, `access`, `backup`, `stats`, `registry`). Spec generated to `web/api/swagger.json` (`go generate ./pkg/web`), served at `/api/openapi.json` and rendered with Redoc at `/api-docs` (both behind auth; Redoc vendored, no CDN).

### Grenton Integration

- **Fix: remote sync sessions silently dying on the CLU** - the periodic renew sent all `clientRegister` packets back-to-back; the CLU drops packets in such a burst, so sessions further down the list were never renewed, expired after TTL and stopped reporting (state in vCLU/HA stayed wrong for days, e.g. lights shown on, frozen temperatures). Renew now sends them one at a time, each scheduled by a timer after the previous one (gap = `batchDelay`, at least 50 ms), so the runtime never waits and a stalled runtime can't release them as a burst. Affects v1.0.0 (regression since the switch to fire-and-forget renew).

### Security

- **Secret files are now 0600** - `.vclu.json` (auth hashes, MQTT credentials, Satel PIN, HomeKit PIN) and the plugin `kvstore.json` (API tokens stored by plugins) are written with mode 0600 instead of 0644. Existing installations are tightened automatically on the next config write (`chmod` for `.vclu.json`, atomic rename for `kvstore.json`). `keys.json` was already 0600.

### Integrations

- **Satel: force arm blocked by default** - `ForceArm` now requires `allowForceArm: true` (it arms despite violated zones, weakening protection). Enforced in Go like the disarm guard.
- **Satel web panel** - new "Satel" page under Integrations: connection form (host/port/PIN/integration key, poll interval, arm mode, allowDisarm with warning) with **Test connection** (`satel.TestConnection` — dials ETHM-1, reads panel model/version via 0x7E, validates the encryption key), **panel scan** (`Panel.Scan` reads names of all zones/partitions/outputs via 0xEE in the session goroutine) with checkbox tables that compile back to range strings, and a **live state** tab (partitions/zones/outputs/temperatures from the Go cache, 3s refresh). API: `/api/satel/{status,config,test,scan,state}`. Secrets are write-only (empty form field keeps the stored value).
- **Satel Integra** - first non-Grenton native integration. New `pkg/satel/` implements the ETHM-1 Plus integration protocol (TCP :7094): frame encoding with CRC + byte stuffing, optional AES-192 encryption, panel identification (0x7E/0x7C), state polling with delta detection, device name reading (0xEE) and control commands (arm/disarm/clear alarm/outputs). All I/O runs in a dedicated goroutine — Lua reads cached state and drains events via `__go_satel_poll_event` (work-queue safe, no RunLoop blocking). Lua objects `SatelZone`/`SatelOutput`/`SatelPartition`/`SatelThermometer` inherit Virtual\* classes, register as `satel.zone.N` etc. and expose to MQTT/HA/HomeKit/MCP out of the box. Configured via `satel` section in `.vclu.json`; `disarm`/`clearAlarm` are **blocked by default** (`allowDisarm: false`). Covered by protocol test vectors (CRC, AES from public reference implementations) and an in-process fake Integra TCP server (plain + encrypted).

## v1.0.0 (2026-06-08)

First public release.

### Core

- **Lua runtime engine** - sandboxed Lua 5.1 via gopher-lua with hot-reload, EventBus, StateBus, timers (`setInterval`, `setTimeout`, cron)
- **Object registry** - unified `_registry` with type mapping (DOUT, DIMMER, ROLLER, DIN, AnalogOUT), `expose()` auto-registration, `onChange()` subscriptions
- **Virtual devices** - VirtualSwitch, VirtualDimmer, VirtualRoller, VirtualNumber, VirtualText with full state management
- **Remote devices** - RemoteSwitch, RemoteLight, RemoteDimmer, RemoteCover, RemoteSensor proxying real Grenton CLU via encrypted UDP
- **Module system** - auto-loaded `modules/*.lua` scripts for user automation, scenes, schedules
- **Plugin system** - sandboxed Lua plugins with KV store, lifecycle hooks, permission model, hot-loading
- **Channel-based work queue** - replaced engine mutex with fast/slow queues and an `engineState` state machine; per-item panic recovery (one crash no longer kills the run loop)
- **Async MQTT I/O** - fire-and-forget publish, async connect/subscribe, non-blocking event polling

### Grenton Integration

- **Full protocol compatibility** - UDP discovery, AES-128-CBC encryption, TFTP server, client reporting
- **Object Manager pairing** - TFTP-based config exchange, `config.txt` + `CONFIG.JSON` generation
- **Remote subscriptions** - optimistic updates, fire-and-forget commands (`__go_send_command_noreply`), periodic `clientRegister` re-registration instead of destroy+recreate
- **Multi-CLU** - execute Lua on any registered CLU from web console
- **Sensor import from OM** - ONE_WIRE, PANELSENSTEMP, PANELSENSLIGHT, HUMIDITY_SENSOR parsing; `RemoteThermometer` + parametrized `RemoteValueSensor` with temperature/illuminance/humidity mappings

### Integrations

- **MQTT** - embedded broker (mochi-mqtt) + client, per-object access control
- **Home Assistant** - MQTT auto-discovery with device classes, availability topics
- **HomeKit** - native Apple HomeKit bridge (brutella/hap), accessory protocol
- **Prometheus** - time-series metrics collection, `/metrics` endpoint, custom `metric()` API
- **HTTP client** - GET/POST/PUT/DELETE from Lua for webhooks and external APIs

### AI / MCP

- **MCP server** - 36+ tools for AI agents (Claude, Codex, Gemini)
- **Layer 1** - device control, scenes, registry, logs, metrics, dashboards
- **Layer 2 (Dev Mode)** - code read, draft write, sandbox test, promote-to-production pipeline
- **Per-bot access control** - API keys, profile assignments, `botCanRead`/`botCanControl` filtering
- **Agent memory** - persistent context between sessions via `vclu_context_save`

### Web UI

- **16+ pages** - Status, Settings, Wizard, Editor, Tools Console, Dashboards, Backup, Debug, MQTT, HomeKit, MCP, Access Control, Plugins, OM Files
- **Lua editor** - Monaco-based with syntax highlighting, autocompletion, validation, search, diff view, draft management
- **Interactive console** - terminal-style command/result log with JSON tree rendering, command history, local + remote execution
- **Dashboard builder** - tab groups, widget registry, real-time state updates
- **5-step setup wizard** - device type, modules, Grenton keys, security, finish
- **i18n** - English + Polish

### Security

- **Authentication** - bcrypt passwords, 12h sessions, SameSite=Strict cookies
- **CSRF protection** - token-based, auto-injected in all templates
- **API keys** - SHA-256 hashed, per-bot MCP authentication
- **Profile-based access control** - named profiles with per-object overrides, `full-access` built-in, auto-migration from legacy format

### Hardware

- **GPIO** - Raspberry Pi (ARM64) support with `GPIO_DOUT` (relay), `GPIO_DIN` (button), pin registry, input polling with debounce
- **Mock controller** - GPIO simulation for development on non-Pi platforms

### Infrastructure

- **Single binary** - ~13 MB on ARM64, ~12.8 MB RAM on Raspberry Pi
- **Docker** - multi-stage Alpine image (~45 MB), docker-compose with host networking
- **Systemd** - service file with security hardening (NoNewPrivileges, ProtectSystem)
- **Backup/Restore** - ZIP-based with auto-backup scheduling, restore with safety backup
- **CI/CD** - GitHub Actions: test + vet + lint, GoReleaser multi-arch releases (linux/amd64, arm64, armv7, armv6, darwin/arm64)
- **One-line install** - `curl -sSL https://vclu.pl/install.sh | sudo bash`
- **API naming standardization** - `HttpRequest`/`HttpListener` → `HTTPRequest`/`HTTPListener`, removed legacy OM compatibility shims

### License

Business Source License 1.1 (BSL)

---

## Roadmap

Items considered for future releases:

- **Plugin marketplace** - community plugin registry with install/update from UI
