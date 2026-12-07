# SSU Dorm Menu Bot

GitHub Actions based Go automation for Soongsil University dorm cafeteria menus.

Scheduled jobs run on GitHub-hosted `ubuntu-latest` runners. This repository does not use self-hosted lab runners.

## What It Does

- Every Monday, crawl the dorm cafeteria menu page, commit `data/menus.json`, and notify Telegram with crawl success or failure. The first attempt is 06:00 KST so the 07:00 daily send can use this week's menu when it is already posted. Extra attempts at 10:00, 12:00, and 15:00 KST retry if the cafeteria table is still empty.
- Reach the dorm site through a Surfshark VPN server in Korea. The site answers requests from other countries with its hosting provider's maintenance page instead of the menu table.
- Every day at 07:00 KST, read `data/menus.json` and send that date's lunch and dinner through Telegram.
- Run without any external server or always-on process.

Source URL format:

```text
https://ssudorm.ssu.ac.kr/SShostel/mall_main.php?viewform=B0001_foodboard_list&gyear=YYYY&gmonth=MM&gday=DD
```

## Local Commands

```bash
go test ./...
go run ./cmd/crawl-weekly
go run ./cmd/send-daily -date 2026-06-01 -dry-run
```

## Message Examples

```text
✅ 식단 크롤링 완료
⏰ timestamp: 2026/06/01 03:00:05 KST
📅 period: 2026/06/01 월요일 ~ 2026/06/07 일요일
🍱 days: 7
🗂 file: data/menus.json
```

```text
❌ 식단 크롤링 실패
⏰ timestamp: 2026/06/01 03:00:05 KST
🌐 source: https://ssudorm.ssu.ac.kr/...
🧾 reason: network timeout
```

```text
🍽️ 2026/06/01 월요일 기숙사 식단

🌤️ 중식
- 쌀밥
- 소불고기
- 김치

🌙 석식
- 토마토스파게티
- 요구르트
```

## GitHub Secrets

Set these repository secrets before enabling the workflows:

- `TELEGRAM_BOT_TOKEN`
- `TELEGRAM_CHAT_ID`

Set these secrets in the `surfshark` environment (Settings > Environments > surfshark). The crawl job names that environment, so only that job can read them:

- `SURFSHARK_OPENVPN_USER` and `SURFSHARK_OPENVPN_PASSWORD`, the Surfshark manual-setup credentials for the crawl workflow's VPN container

To generate the Surfshark credentials, sign in to your Surfshark account, open VPN > Manual setup, choose OpenVPN, and select Generate credentials. They are service credentials, not the account email and password.

## VPN Path

The dorm site serves the menu table only to Korean IPs, and GitHub-hosted runners sit outside Korea. The crawl workflow therefore starts a `gluetun` container that connects to Surfshark over OpenVPN on a South Korean server and exposes an HTTP proxy on `127.0.0.1:8888`. The crawler reads `HTTPS_PROXY` and sends the dorm request through that proxy. `NO_PROXY=api.telegram.org` keeps Telegram notifications on the runner's own line, so a failure notice still goes out when the VPN is down.

Surfshark's Korean endpoints do not all answer the same way. In a measurement on 2026-12-08 (KST), 3 of 12 endpoints served the menu table (`61.97.243.107`, `61.97.243.118`, `61.97.244.82`), 5 served the maintenance page (the `84.233.167.x` group), and 4 did not complete the OpenVPN handshake (the `93.152.212.x` group). The workflow tries the three working endpoints in order, so one dead endpoint does not stop the crawl.

The `Start VPN proxy` step tries each endpoint for up to 75 seconds and skips an endpoint whose container stops. If none connects, it sends a Telegram failure message with the run link. `Wait for VPN proxy` runs right before the crawl and gives a dropped tunnel up to 180 seconds to reconnect before it sends a failure message with the run link as well.

To crawl from a machine outside Korea, start the container that the `Start VPN proxy` step in `.github/workflows/crawl-weekly.yml` runs, then set `HTTPS_PROXY` to its proxy address.

## Schedule Notes

GitHub Actions cron uses UTC. Each crawl starts five minutes before its target KST time, then `scripts/wait-until-kst.sh` waits until that exact KST time. The weekly crawl also reruns later on Monday because the cafeteria often posts lunch and dinner after 06:00 KST. Unchanged menus are not rewritten, so later retries do not create extra commits or Telegram success messages.
