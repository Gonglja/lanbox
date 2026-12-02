# lanbox 构建入口
#
#   make            等价于 make dist（全部平台的静态二进制 + 校验和）
#   make build      只编本机架构
#   make dist       交叉编译 linux/amd64、linux/arm64、linux/armv7、linux/386
#                   同时产出 CLI（lanbox-cli）、Windows 客户端（lanbox-agent）与飞牛 fpk
#   make windows    只编 Windows 的 exe（amd64/arm64，服务端 + CLI + 客户端）
#   make agent      只编 Windows 客户端（lanbox-agent，含托盘与剪贴板监听）
#   make client     把纯 web 客户端打成单文件 dist/lanbox-client.html
#   make fpk        打飞牛 fnOS 应用包 dist/lanbox-fpk-{x86,arm}.fpk
#   make fpk-icons  重新生成 deploy/fpk 里的包图标与桌面入口图标
#   make android    打 Android APK（需 JAVA_HOME=JDK17-21 + SDK35 + NDK27）
#   make android-keystore 生成侧载签名（只需一次）
#   make test       跑全部测试
#   make check      gofmt + go vet + test（提交前自检）
#   make clean      清掉 dist/ 与本机二进制
#
# 所有产物都是 CGO_ENABLED=0 的静态二进制，可直接拷到目标机器运行。
#
# 约定：**recipe 行（Tab 开头、会被 shell 执行）只用 ASCII**。
# 中文在 GBK 控制台（Windows 默认 cp936）下会让 sh 把多字节字符的尾字节
# 当成下一个字符吃掉，"make check" 曾因此报 unexpected EOF；注释和 ## 说明
# 不经过 shell，中文不受影响。

APP      := lanbox
CMD      := ./cmd/lanbox
CLI      := lanbox-cli
CLI_CMD  := ./cmd/lanbox-cli
AGENT    := lanbox-agent
AGENT_CMD := ./cmd/lanbox-agent
# Wails 需要 desktop,production 标签；GUI 程序用 -H windowsgui 不带控制台窗口。
AGENT_TAGS := desktop,production
AGENT_LDFLAGS = $(LDFLAGS) -H=windowsgui
DIST     := dist
ANDROID_SDK ?= $(HOME)/AppData/Local/Android/Sdk
ANDROID_NDK ?= $(ANDROID_SDK)/ndk/27.0.12077973
ANDROID_SO  := android/app/src/main/jniLibs/arm64-v8a/liblanbox.so
ANDROID_GO  := ./mobile/jni
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GOFLAGS  := -trimpath
LDFLAGS  := -s -w -X main.version=$(VERSION)
# Windows 服务端用 GUI 子系统（无控制台窗口）；CLI 必须保持控制台。
WIN_GUI  := -H windowsgui

# 交叉编译目标：os/arch[/GOARM]。Windows 单独成组，产物带 .exe 后缀。
TARGETS  := linux/amd64 linux/arm64 linux/arm/7 linux/386
WINTARGETS := windows/amd64 windows/arm64
# fpk 目标：fnOS 只区分 x86 / arm（都是 64 位）。用 "平台:GOARCH" 形式。
FPK_TARGETS := x86:amd64 arm:arm64

HOST_OS   := $(shell go env GOOS)
HOST_ARCH := $(shell go env GOARCH)
# 在 Windows 上本机编译时产物需要 .exe 后缀。
ifeq ($(HOST_OS),windows)
EXE := .exe
else
EXE :=
endif

# 宿主就是 Windows 时，make build 的服务端同样用 GUI 子系统。
HOST_GUI :=
ifeq ($(HOST_OS),windows)
HOST_GUI := $(WIN_GUI)
endif

PREFIX ?= /usr/local

.PHONY: all build dist windows agent client fpk fpk-icons android android-keystore android-env checksums test vet fmt check run install clean help

all: dist

## build: 编译本机架构到 ./lanbox 与 ./lanbox-cli
build:
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags "$(HOST_GUI) $(LDFLAGS)" -o $(APP)$(EXE) $(CMD)
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(CLI)$(EXE) $(CLI_CMD)
	@echo "built ./$(APP)$(EXE) and ./$(CLI)$(EXE) ($(HOST_OS)/$(HOST_ARCH), version $(VERSION))"

## dist: 交叉编译全部目标（Linux + Windows + fpk）到 dist/
dist:
	@mkdir -p $(DIST)
	@cp LICENSE $(DIST)/LICENSE
	@set -eu; \
	for t in $(TARGETS); do \
		os=$${t%%/*}; \
		rest=$${t#*/}; \
		arch=$${rest%%/*}; \
		goarm=$${rest#*/}; \
		if [ "$$goarm" = "$$rest" ]; then goarm=""; fi; \
		suffix=""; \
		if [ -n "$$goarm" ]; then suffix="v$$goarm"; fi; \
		name=$(APP)-$$os-$$arch$$suffix; \
		gui=""; \
		if [ "$$os" = "windows" ]; then gui="$(WIN_GUI)"; fi; \
		echo "==> $$name  ($$os/$$arch GOARM=$${goarm:-n/a})"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch GOARM=$$goarm \
			go build $(GOFLAGS) -ldflags "$$gui $(LDFLAGS)" -o $(DIST)/$$name $(CMD); \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch GOARM=$$goarm \
			go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(DIST)/$(CLI)-$$os-$$arch$$suffix $(CLI_CMD); \
	done
	@$(MAKE) --no-print-directory windows
	@$(MAKE) --no-print-directory client
	@$(MAKE) --no-print-directory fpk
	@$(MAKE) --no-print-directory checksums

## windows: 交叉编译 Windows exe（amd64/arm64，服务端 + CLI + 客户端）
## 在 Windows 上（没有 POSIX shell）请改用：powershell -ExecutionPolicy Bypass -File build-windows.ps1
windows:
	@mkdir -p $(DIST)
	@set -eu; \
	for t in $(WINTARGETS); do \
		os=$${t%%/*}; \
		arch=$${t#*/}; \
		name=$(APP)-$$os-$$arch.exe; \
		echo "==> $$name  ($$os/$$arch)"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			go build $(GOFLAGS) -ldflags "$(WIN_GUI) $(LDFLAGS)" -o $(DIST)/$$name $(CMD); \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(DIST)/$(CLI)-$$os-$$arch.exe $(CLI_CMD); \
		echo "==> $(AGENT)-$$os-$$arch.exe  ($$os/$$arch, GUI)"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			go build -tags $(AGENT_TAGS) $(GOFLAGS) -ldflags "$(AGENT_LDFLAGS)" \
				-o $(DIST)/$(AGENT)-$$os-$$arch.exe $(AGENT_CMD); \
	done

## agent: 编译本机的 Windows 客户端（lanbox-agent.exe，托盘 + 剪贴板监听）
agent:
ifeq ($(HOST_OS),windows)
	CGO_ENABLED=0 go build -tags $(AGENT_TAGS) $(GOFLAGS) \
		-ldflags "$(AGENT_LDFLAGS)" -o $(AGENT)$(EXE) $(AGENT_CMD)
	@echo "built ./$(AGENT)$(EXE) (version $(VERSION))"
else
	@echo "lanbox-agent runs on Windows only; use 'make windows' to cross compile" >&2
	@exit 1
endif

## android: build liblanbox.so and package the release APK into dist/
android: android-env $(ANDROID_SO)
	@printf 'sdk.dir=%s\n' "$$(cygpath -m "$(ANDROID_SDK)" 2>/dev/null || echo "$(ANDROID_SDK)")" > android/local.properties
	cd android && ./gradlew :app:assembleRelease
	@if [ -f android/keystore.properties ]; then \
		cp android/app/build/outputs/apk/release/app-release.apk $(DIST)/lanbox-android.apk; \
		echo "built $(DIST)/lanbox-android.apk"; \
	else \
		cp android/app/build/outputs/apk/release/app-release.apk $(DIST)/lanbox-android-debug.apk; \
		echo "warn: no android/keystore.properties, debug-signed -> $(DIST)/lanbox-android-debug.apk"; \
	fi

## android-keystore: create the sideload signing key (once; back up jks + passwords)
android-keystore:
	@test -f android/lanbox-release.jks && { echo "android/lanbox-release.jks already exists, refuse to overwrite"; exit 1; } || true
	@KT="$(JAVA_HOME)/bin/keytool"; [ -x "$$KT" ] || KT="$(JAVA_HOME)/bin/keytool.exe"; "$$KT" -genkeypair -v -keystore android/lanbox-release.jks -alias lanbox \
	  -keyalg RSA -keysize 2048 -validity 10000 \
	  -storepass lanbox123 -keypass lanbox123 \
	  -dname "CN=lanbox, O=lanbox"
	@printf 'storeFile=lanbox-release.jks\nstorePassword=lanbox123\nkeyAlias=lanbox\nkeyPassword=lanbox123\n' > android/keystore.properties
	@echo "created android/lanbox-release.jks + android/keystore.properties (keep both safe)"

## client: 把纯 web 客户端（client/）打成单文件 dist/lanbox-client.html
client:
	@mkdir -p $(DIST)
	go run ./tools/buildclient -root . -out $(DIST)/lanbox-client.html

## fpk: 打飞牛 fnOS 应用包（dist/lanbox-fpk-x86.fpk 与 dist/lanbox-fpk-arm.fpk）
fpk:
	@mkdir -p $(DIST)
	@set -eu; \
	for t in $(FPK_TARGETS); do \
		plat=$${t%%:*}; \
		arch=$${t#*:}; \
		stage=$(DIST)/.fpk-$$plat; \
		rm -rf $$stage; mkdir -p $$stage; \
		echo "==> $(APP)-fpk-$$plat.fpk  (linux/$$arch)"; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch \
			go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $$stage/$(APP) $(CMD); \
		go run ./tools/buildfpk -template deploy/fpk -bin $$stage/$(APP) \
			-platform $$plat -version "$(VERSION)" -out $(DIST)/$(APP)-fpk-$$plat.fpk; \
		rm -rf $$stage; \
	done

## fpk-icons: 重新生成 deploy/fpk 里的包图标与桌面入口图标
fpk-icons:
	go run ./tools/buildfpk -icons deploy/fpk

# NDK 自带 clang 的宿主标签（Windows/MSYS 下是 windows-x86_64）
NDK_HOST_TAG := $(shell uname -s | sed -e 's/^MINGW.*/windows-x86_64/' -e 's/^MSYS.*/windows-x86_64/' -e 's/^CYGWIN.*/windows-x86_64/' -e 's/^Linux/linux-x86_64/' -e 's/^Darwin/darwin-x86_64/')
ANDROID_CC := $(ANDROID_NDK)/toolchains/llvm/prebuilt/$(NDK_HOST_TAG)/bin/aarch64-linux-android26-clang

## android-env: check Android build prerequisites
android-env:
	@test -n "$(JAVA_HOME)" || { echo "JAVA_HOME is not set (need JDK 17-21)"; exit 1; }
	@test -d "$(ANDROID_SDK)/platforms/android-35" || { echo "missing SDK platform android-35"; exit 1; }
	@test -d "$(ANDROID_NDK)" || { echo "missing NDK: $(ANDROID_NDK)"; exit 1; }
	@test -x "$(JAVA_HOME)/bin/keytool" || test -x "$(JAVA_HOME)/bin/keytool.exe" || { echo "keytool not found under JAVA_HOME"; exit 1; }
	@echo "android env ok: JAVA_HOME=$(JAVA_HOME) NDK=$(ANDROID_NDK) clang=$(NDK_HOST_TAG)"

# Use wildcard instead of $(shell find): on Windows the shell find may be
# C:\Windows\System32\find.exe, which returns nothing -> make would think
# liblanbox.so is always up to date and never rebuild it.
ANDROID_SRCS := $(wildcard mobile/*.go mobile/jni/*.go internal/*.go internal/*/*.go) go.mod

$(ANDROID_SO): $(ANDROID_SRCS)
	@mkdir -p $(dir $@)
	CGO_ENABLED=1 GOOS=android GOARCH=arm64 CC="$(ANDROID_CC)" \
	  go build -buildmode=c-shared -trimpath -ldflags "-s -w" -o $@ $(ANDROID_GO)

## checksums: 生成并打印 dist/SHA256SUMS
checksums:
	@cd $(DIST) && sha256sum $(APP)-* LICENSE > SHA256SUMS && cat SHA256SUMS

## test: 跑全部测试
test:
	go test ./... -count=1

## vet: 静态检查
vet:
	go vet ./...

## fmt: 格式化全部 Go 代码
fmt:
	gofmt -l -w .

## check: 提交前自检（格式 + 静态检查 + 测试）
check:
	@files=$$(gofmt -l . | grep -v '^$$' || true); \
	if [ -n "$$files" ]; then \
		echo "gofmt: these files are not formatted:"; \
		echo "$$files"; \
		echo "run 'make fmt' to fix them"; \
		exit 1; \
	fi; \
	echo "gofmt: ok"
	go vet ./...
	go test ./... -count=1

## run: 本机前台运行（数据在 ./data）
run:
	go run $(CMD) -config config.json

## install: 安装到 PREFIX/bin（默认 /usr/local/bin）
install: build
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 0755 $(APP) $(DESTDIR)$(PREFIX)/bin/$(APP)
	install -m 0755 $(CLI) $(DESTDIR)$(PREFIX)/bin/$(CLI)
	@echo "installed $(APP) and $(CLI) into $(DESTDIR)$(PREFIX)/bin"

## clean: 清理构建产物
clean:
	rm -rf $(DIST) $(APP) $(CLI) $(AGENT) $(APP).exe $(CLI).exe $(AGENT).exe

## help: 列出可用目标
help:
	@echo "usage: make <target>"
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/^## /  /'
