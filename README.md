# SyMeet Connect — Go + Gin meeting invitation MVP

SyMeet creates unique meeting invitations, prepares WhatsApp messages, and provides a browser/Android-browser meeting experience using LiveKit WebRTC.

## What is included
- Go + Gin REST API and SQLite persistence.
- Sender dashboard for recipient number, custom text and meeting title.
- Unique, expiring invitation URLs.
- WhatsApp Click-to-Chat handoff (prefilled text). Optional WhatsApp Cloud API server-side sending.
- Recipient invitation page with incoming-meeting screen, Accept/Decline, camera/microphone permission and LiveKit video room.
- Responsive web UI and installable PWA manifest/service worker. The same recipient UI works in Android Chrome and desktop browsers.

## Important behavior / limitations
- This project does not silently start a call, open a camera, or force a recipient to join. The recipient must open the invitation, accept, and grant browser camera/microphone permissions.
- A browser/PWA cannot guarantee an incoming notification when it is fully closed without a configured push service and user-granted notification permission. This starter displays the incoming-call screen when the invite is opened.
- WhatsApp Click-to-Chat opens WhatsApp with text prefilled; the sender presses Send. For automatic delivery, configure an approved WhatsApp Business Cloud API number and use approved templates where WhatsApp policy requires them.
- The recipient platform is a responsive installable PWA, not a signed native APK. It runs in Android Chrome and desktop browsers.
- For production, serve over HTTPS, configure a public LiveKit deployment, TURN, authentication, rate limiting, CSRF/origin protection, data retention and abuse controls. Do not expose development credentials.

## Local development
Requirements: Go 1.23+, Docker + Docker Compose.

```bash
cp .env.example .env
docker compose up --build
```
Open http://localhost:8080. For local testing, LiveKit is configured on ws://localhost:7880.

If running Go directly:
```bash
go mod tidy
go run ./cmd/server
```
Start LiveKit separately using the included `livekit.yaml` or your own LiveKit server.

## WhatsApp Cloud API
Set `WHATSAPP_PHONE_NUMBER_ID`, `WHATSAPP_ACCESS_TOKEN` and optionally `WHATSAPP_GRAPH_VERSION` in `.env`. Configure the business number and recipient opt-in in Meta WhatsApp Manager. Without these values, the dashboard supplies a `wa.me` handoff link instead of sending automatically.

## Public deployment
1. Deploy Go service and LiveKit on public infrastructure.
2. Set `PUBLIC_BASE_URL=https://your-domain.example`.
3. Set `LIVEKIT_URL=wss://your-livekit-domain.example`.
4. Configure LiveKit API key/secret consistently on the LiveKit server and Go app.
5. Use valid TLS certificates and allow the required LiveKit UDP/TCP media ports.
6. Set a long random `APP_SECRET`; then add real user authentication and authorization before exposing the dashboard publicly.

## API
- `POST /api/meetings` — `{ "recipient":"+91...", "message":"...", "title":"..." }`
- `GET /api/meetings` — recent meetings
- `GET /api/meetings/:id` — invitation details
- `POST /api/meetings/:id/status` — `{ "status":"ringing|accepted|declined|ended" }`
- `POST /api/meetings/:id/token` — `{ "identity":"guest-..." }`
- `POST /api/meetings/:id/notify` — send via Cloud API if configured, otherwise return handoff URL

## Security checklist before production
- Add sender accounts and per-meeting authorization; this starter API is intentionally a local MVP.
- Restrict CORS to your domain; add request validation, throttling and audit logs.
- Do not treat possession of an invitation ID as strong identity verification.
- Use short-lived, role-scoped LiveKit tokens and avoid exposing API secrets to browsers.
- Add Web Push with VAPID and explicit notification opt-in if background incoming-call notifications are required.
