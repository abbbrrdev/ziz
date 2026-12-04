# Ziz — монорепо:
#   server/   Go-сервер: Telegram, WhatsApp, звонки, брони, ИИ, API для компьютеров
#   macos/    Ziz для Mac (Swift): иконка в меню-баре, ⌥Space, панель-остров
#   windows/  Ziz для Windows (Go): иконка в трее, Ctrl+Alt+Space, панель сверху
HOST       ?= botest@100.95.143.21
SERVER_URL ?= $(shell grep -E '^ZIZ_DESKTOP_URL=' server/.env 2>/dev/null | tail -1 | cut -d= -f2-)
IMESSAGE_RELAY_SIGN_IDENTITY ?= Ziz iMessage Relay
IMESSAGE_RELAY_DIR ?= /Users/Shared/ziz
IMESSAGE_RELAY_BINARY ?= $(IMESSAGE_RELAY_DIR)/ziz
IMESSAGE_RELAY_CHAT_DB ?= $(HOME)/Library/Messages/chat.db
IMESSAGE_RELAY_LABEL ?= kz.ziz.imessage-relay

.PHONY: test server deploy macos windows imessage-relay-update places-update

test:      ## проверки сервера и Windows-клиента
	cd server && go vet ./... && go test ./...
	cd windows && GOOS=windows GOARCH=amd64 go vet .

server:    ## собрать сервер для Linux (с WhatsApp) → server/bin/
	$(MAKE) -C server wa-server

deploy:    ## выкатить сервер: make deploy [HOST=user@host]
	cd server && deploy/deploy-server.sh $(HOST)

places-update: ## обновить справочник OSM Казахстана на сервере (Астана, Алматы и другие города)
	arch=$$(ssh $(HOST) uname -m); case $$arch in aarch64|arm64) goarch=arm64;; *) goarch=amd64;; esac; \
	cd server && CGO_ENABLED=0 GOOS=linux GOARCH=$$goarch go build -o bin/ziz-places-geocode-linux ./cmd/ziz-places
	ssh $(HOST) mkdir -p /tmp/ziz-places
	scp server/deploy/update-places.sh $(HOST):/tmp/ziz-places/update-places.sh
	scp server/bin/ziz-places-geocode-linux $(HOST):/tmp/ziz-places/ziz-places-geocode
	ssh -t $(HOST) bash /tmp/ziz-places/update-places.sh --install

macos:     ## собрать Ziz для Mac → macos/build/Ziz.app (нужен Xcode)
	macos/build.sh

windows:   ## собрать Ziz для Windows → windows/bin/Ziz.exe (адрес сервера из server/.env)
	@test -n "$(SERVER_URL)" || { echo "задай ZIZ_DESKTOP_URL в server/.env"; exit 1; }
	cd windows && GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w -X main.defaultServer=$(SERVER_URL)" -o bin/Ziz.exe .
	@./fetch-agent-desktop.sh win-x64 || echo "⚠️  agent-desktop не встроен — см. сообщение выше (нужен на компьютере рядом с Ziz.exe или в PATH)"
	@echo "✅ windows/bin/Ziz.exe (сервер $(SERVER_URL)) — скопируй windows/bin/ на компьютер и запусти"

imessage-relay-update: ## Mac: собрать, стабильно подписать и перезапустить relay с проверкой FDA
	@test "$$(uname -s)" = Darwin || { echo "Эта цель запускается только на Mac"; exit 1; }
	@security find-identity -v -p codesigning 2>/dev/null | grep -F '"$(IMESSAGE_RELAY_SIGN_IDENTITY)"' >/dev/null || { echo "Не найден сертификат ‘$(IMESSAGE_RELAY_SIGN_IDENTITY)’. Создай его один раз: Связка ключей → Ассистент сертификации → Создать сертификат → тип ‘Подписание кода’."; exit 1; }
	$(MAKE) -C server build
	@mkdir -p "$(IMESSAGE_RELAY_DIR)"
	@tmp="$(IMESSAGE_RELAY_DIR)/.ziz.new.$$$$"; rm -f "$$tmp"; cp server/bin/ziz "$$tmp"; chmod 755 "$$tmp"; codesign --force --sign "$(IMESSAGE_RELAY_SIGN_IDENTITY)" "$$tmp"; codesign --verify --strict --verbose=2 "$$tmp"; mv -f "$$tmp" "$(IMESSAGE_RELAY_BINARY)"
	@echo "✅ подписанный relay: $(IMESSAGE_RELAY_BINARY)"
	@"$(IMESSAGE_RELAY_BINARY)" imessage-relay --check --db "$(IMESSAGE_RELAY_CHAT_DB)" || { echo "Full Disk Access не сохранился. В System Settings → Privacy & Security → Full Disk Access добавь $(IMESSAGE_RELAY_BINARY), затем повтори цель."; exit 1; }
	@uid="$$(id -u)"; plist="$$HOME/Library/LaunchAgents/$(IMESSAGE_RELAY_LABEL).plist"; if test -f "$$plist"; then launchctl bootout "gui/$$uid/$(IMESSAGE_RELAY_LABEL)" 2>/dev/null || true; launchctl bootstrap "gui/$$uid" "$$plist"; launchctl kickstart -k "gui/$$uid/$(IMESSAGE_RELAY_LABEL)"; echo "✅ launchd relay перезапущен"; else echo "Relay ещё не установлен: после этой подписи запусти server/deploy/install-imessage-relay.sh …"; fi
