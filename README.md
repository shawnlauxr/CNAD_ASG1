# Tanjong Table

Tanjong Table is a prototype for a Singapore café that takes pickup orders. Customers can browse the menu, place an order and check its status on a mobile phone or laptop. Kitchen staff can advance paid orders through preparation and collection.

## Architecture

![Tanjong Table solution architecture](docs/solution-architecture.png)


<!-- ```mermaid
flowchart TD
  Browser["Customer or kitchen browser"]
  subgraph Net["Docker Compose bridge network: cafe"]
    Front["Go frontend · :8080"]
    Menu["Go menu service · :8080"]
    Order["Go order service · :8080"]
    Payment["Go payment simulator · :8080"]
    MenuDB[("menu-data · SQLite /data/menu.db")]
    OrderDB[("order-data · SQLite /data/order.db")]
    Front -->|"Menu and staff menu requests"| Menu
    Front -->|"Checkout, history and kitchen requests"| Order
    Order -->|"Read current prices"| Menu
    Order -->|"Request simulated payment"| Payment
    Menu --> MenuDB
    Order --> OrderDB
  end
  Browser -->|"HTTP · host port 8080 by default"| Front
``` -->

The menu and order services own separate embedded SQLite databases. The order service snapshots item names and prices when it creates an order, so later menu changes do not alter the bill. All prices are in integer Singapore cents. The payment service holds no card or customer data and requires no external API.

## Run locally

1. Install and start Docker Desktop with Linux containers and Docker Compose.
2. Copy `.env.example` to `.env` and set `STAFF_TOKEN` to a long unique secret. For a deterministic demo, set `PAYMENT_SUCCESS_RATE=1`. The default, 0.80, allows random rejection. Use `0` to reproduce rejection.
3. Run `docker compose up -d --build --wait` from this directory. Run `docker compose ps` to see each service's health. A first build requires access to Docker Hub and the Go module proxy.
4. Visit [http://localhost:8080](http://localhost:8080). For a mobile demo, use the laptop's LAN address and the published port on the same trusted network.
5. Browse and add items, select **Review & Checkout**, enter a pickup name and choose ASAP or a time within the next seven days. Select **Pay Now (Simulated)** to pay and open the itemised order screen. Open **Order history** to see its payment and pickup status. While the page is open, the history refreshes automatically every 40 seconds. Use **Refresh status** to check immediately. Open **Staff kitchen** at `/staff`, enter your configured token and load the orders. Progress a paid order from Preparing to Ready to Collected.
6. Run `docker compose down` to stop the stack. A normal restart or rebuild preserves both named volumes.

`APP_PORT` changes the published port. The default setup uses local HTTP. For an HTTPS deployment, terminate TLS in front of the frontend and set `COOKIE_SECURE=true` before putting the app into service.

## API

| Method and path | Owner | Behaviour |
|---|---|---|
| GET / | Frontend | Serves the web app and starts a browser session with an opaque cookie. |
| GET /api/menu | Menu | Lists available items. |
| PUT /api/staff/menu | Menu | Adds or updates a menu item. Requires staff bearer token and JSON with id, name, description and price in cents. |
| POST /api/orders | Order | Uses current menu prices and records the order. Accepts JSON such as `{"items":[{"id":1,"quantity":2}],"pickup_name":"Demo Customer","pickup_at":""}`. Use an empty pickup time for ASAP, or send an RFC3339 timestamp for scheduled pickup. Requires browser session. |
| GET /api/orders/{id} | Order | Returns the session-owned order for the pickup tracking screen. |
| GET /api/orders | Order | Lists up to 100 orders for the current browser session. |
| POST /api/orders/{id}/retry | Order | Retries a failed simulated payment for a session-owned order. |
| GET /api/staff/orders | Order | Lists paid kitchen orders. Requires staff bearer token. |
| PATCH /api/staff/orders/{id} | Order | Advances kitchen status. Requires staff bearer token and JSON such as `{"status":"PREPARING"}`. |
| POST /charge | Payment | Accepts `{"amount":1380}` and returns an approval decision. Accessible only through the Docker network. |
| GET /health | Each service | Process readiness. Menu and order also check their database. |

The browser keeps history in the current browser profile through a random, HttpOnly, SameSite cookie. Staff endpoints require an environment-supplied token and enforce allowed status changes. Inputs are size-limited and validated, SQL uses bound parameters, containers run as a non-root user, and the frontend is the only published port. The shared staff token and session-only customer history are prototype trade-offs. The application has no individual staff accounts or image scan results.

