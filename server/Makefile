VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
LDFLAGS  = -s -w -X github.com/rauan/ziz/internal/app.Version=$(VERSION)
AGENT    = $(HOME)/Library/LaunchAgents/kz.ziz.agent.plist

.PHONY: run chat doctor build test install-agent uninstall-agent logs wa wa-server

run:            ## запустить бота в iMessage
	go run ./cmd/ziz

chat:           ## поговорить с Ziz в терминале
	go run ./cmd/ziz chat

doctor:         ## проверить доступы и ключи
	go run ./cmd/ziz doctor

test:
	go vet ./... && go test ./...

build:          ## собрать bin/ziz для Mac на Apple Silicon
	GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/ziz ./cmd/ziz

install-agent:  ## автозапуск при входе в систему (launchd), использует готовый bin/ziz
	mkdir -p data
	sed "s|__DIR__|$(CURDIR)|g" deploy/kz.ziz.agent.plist > $(AGENT)
	-launchctl bootout gui/$$(id -u)/kz.ziz.agent 2>/dev/null
	launchctl bootstrap gui/$$(id -u) $(AGENT)
	@echo "Ziz запущен как сервис. Логи: make logs"

uninstall-agent:
	-launchctl bootout gui/$$(id -u)/kz.ziz.agent
	unlink $(AGENT)

logs:
	tail -f data/ziz.log

wa:             ## собрать bin/ziz-wa (Ziz + WhatsApp), нужен Go 1.26+
	whatsapp/build.sh

wa-server:      ## собрать ziz-wa для Linux-сервера
	whatsapp/build.sh server


