# Super cm Bot

[![.github/workflows/go-ci.yml](https://github.com/denis1011101/super_cm_bot/actions/workflows/go-ci.yml/badge.svg)](https://github.com/denis1011101/super_cm_bot/actions/workflows/go-ci.yml)

Bot only for fun.

## Install

1. Clone the repo:
```sh
git clone https://github.com/denis1011101/super_cm_bot.git
cd super_cm_bot
```

2. Install dependencies
```sh
go get github.com/mattn/go-sqlite3
go mod download
```

3. Create a `.env` file based on `.env_example` and add the following:
```sh
cp .env_example .env
# Open .env and add BOT_TOKEN, SPECIFIC_CHAT_ID and GEMINI_API_KEY
# ENVIRONMENT defaults to production; use development for local testing
```

To configure reserve Gemini credentials, set `GEMINI_API_KEYS=primary_key,reserve_key`
in `.env`. A populated list takes precedence over `GEMINI_API_KEY`. When a key
hits a daily quota, the bot tries the next key for that model. Keys from the same
Google Cloud project share the quota.

## Run

1. Run the bot:
```sh
go run main.go
```

## Automation testing

1. Run tests:
```sh
go test -timeout=60s -count=1 ./tests
```

## Manual testing

1. Go to [@BotFather](https://t.me/BotFather)
2. Create test bot
3. Create test group
4. Add test bot to test group
5. Get group_id https://stackoverflow.com/questions/32423837/telegram-bot-how-to-get-a-group-chat-id
6. Put `.env` and set `ENVIRONMENT=development` to use a 4-second command cooldown. Optionally set `DEV_FAKE_USERS=5` to create five test participants on startup, and `DEV_USER_ID=<your telegram id>` (optionally `DEV_USER_NAME`) to register your own account at startup, and `DEV_RESET_DB=true` to wipe the database on start (turn it off after one run)
7. Run the bot

## Usage

The bot supports the following commands:
- `/pen`           - register and spin
- `/giga`          - choose a gigachat from members
- `/unhandsome`    - choose an unhandsome member
- `/toplength`     - show the top 10 by pen length
- `/topgiga`       - show the top 10 gigachats
- `/topunhandsome` - show the top 10 unhandsome members
- `/memory`        - show what AI remembers about you in this chat
- `/forgetme`      - delete what AI remembers about you in this chat

A `/pen` spin can swap your entire length with a random active player in the same chat.
At 5 cm, the odds are about 0.9% for a swap and 1% for a reset. Only your cooldown
restarts. If nobody else is active, you get a regular spin instead.

## Administrative

To check update version every hour, add the following cron job:

```sh
0 * * * * cd /root/apps/super_cm_bot && scripts/restart_bot.sh
```

To build new version, run command:
```sh
./scripts/build.sh
```

## License

[LICENSE](LICENSE)

## Release

A release is a tag `vX.Y.Z` on `main` plus a GitHub Release with the `bot` binary (linux/amd64, built by CI) and `bot.sha256` attached. The release notes list the commit titles since the previous tag.

- `git tag vX.Y.Z && git push origin vX.Y.Z`, or
- Actions → Release → Run workflow (choose minor/patch/major; the version is computed from the last tag).

The release is refused unless the latest Go CI run on that commit is green.

Deploy: `scripts/restart_bot.sh` (cron) downloads `bot` from `releases/latest`, verifies it against `bot.sha256` and restarts the bot only when the checksum differs from the installed binary. A plain push to `main` deploys nothing.

When a release binary starts, the bot announces its tag in `SPECIFIC_CHAT_ID` once. The database tracks sent announcements across restarts.

Before the first release-based deploy, update `scripts/restart_bot.sh` on the server manually (`git pull` or copy the file), because cron runs the local copy of the script.
