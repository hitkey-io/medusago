// Opens every page of the original dashboard against a running MedusaGo stand (scripts/screenshots/reset.sh) and
// reports what went wrong on it: uncaught page errors, console errors, and Admin/Auth API answers with a 4xx/5xx
// status. A page passes when none of these happened and it rendered a heading.
//   bun scripts/screenshots/crawl.mjs [base url]   (exit 1 when a page failed)
import { chromium } from "playwright-core"

const BASE = process.argv[2] || process.env.STAND_URL || "http://localhost:9000"
const browser = await chromium.launch({ channel: "chrome", headless: true })
const context = await browser.newContext({
  viewport: { width: 1435, height: 807 },
  locale: "en-US",
  // `start` runs with NODE_ENV=production: the session cookie is Secure (see shoot.mjs)
  extraHTTPHeaders: { "x-forwarded-proto": "https" },
})
const page = await context.newPage()
const api = async (p) => (await context.request.get(`${BASE}/admin${p}`)).json()

let problems = []
page.on("pageerror", (e) => problems.push(`page error: ${String(e.message).split("\n")[0]}`))
page.on("console", (m) => {
  if (m.type() === "error") problems.push(`console: ${m.text().split("\n")[0].slice(0, 200)}`)
})
page.on("response", async (r) => {
  const u = new URL(r.url())
  if (!/^\/(admin|auth|store)\//.test(u.pathname) || r.status() < 400) return
  let body = ""
  try {
    body = (await r.text()).slice(0, 160)
  } catch {}
  problems.push(`${r.request().method()} ${u.pathname}${u.search} -> ${r.status()} ${body}`)
})

await page.goto(BASE + "/app/login", { waitUntil: "networkidle" })
await page.getByPlaceholder("Email").fill("admin@medusa-test.com")
await page.getByPlaceholder("Password").fill("supersecret")
await page.getByRole("button", { name: "Continue with Email" }).click()
await page.waitForURL((u) => !u.pathname.endsWith("/login"), { timeout: 15000 })

const first = async (list, key, q = "") => {
  try {
    const r = await api(`${list}?limit=1${q}`)
    return r[key]?.[0]?.id
  } catch {
    return undefined
  }
}
const ids = {
  order: await first("/orders", "orders"),
  draft: await first("/draft-orders", "draft_orders"),
  product: await first("/products", "products"),
  collection: await first("/collections", "collections"),
  category: await first("/product-categories", "product_categories"),
  customer: await first("/customers", "customers"),
  group: await first("/customer-groups", "customer_groups"),
  inventory: await first("/inventory-items", "inventory_items"),
  reservation: await first("/reservations", "reservations"),
  promotion: await first("/promotions", "promotions"),
  campaign: await first("/campaigns", "campaigns"),
  priceList: await first("/price-lists", "price_lists"),
  user: await first("/users", "users"),
  region: await first("/regions", "regions"),
  taxRegion: await first("/tax-regions", "tax_regions", "&parent_id=null"),
  salesChannel: await first("/sales-channels", "sales_channels"),
  location: await first("/stock-locations", "stock_locations"),
  profile: await first("/shipping-profiles", "shipping_profiles"),
  tag: await first("/product-tags", "product_tags"),
  type: await first("/product-types", "product_types"),
  pk: await first("/api-keys", "api_keys", "&type=publishable"),
  sk: await first("/api-keys", "api_keys", "&type=secret"),
  workflow: await first("/workflows-executions", "workflow_executions"),
  optionType: await first("/shipping-option-types", "shipping_option_types"),
}
const variant = ids.product
  ? (await api(`/products/${ids.product}?fields=variants.id`)).product?.variants?.[0]?.id
  : undefined

const routes = [
  "/orders", ids.order && `/orders/${ids.order}`,
  "/draft-orders", ids.draft && `/draft-orders/${ids.draft}`,
  "/products", ids.product && `/products/${ids.product}`, variant && `/products/${ids.product}/variants/${variant}`,
  "/collections", ids.collection && `/collections/${ids.collection}`,
  "/categories", ids.category && `/categories/${ids.category}`,
  "/inventory", ids.inventory && `/inventory/${ids.inventory}`,
  "/reservations", ids.reservation && `/reservations/${ids.reservation}`,
  "/customers", ids.customer && `/customers/${ids.customer}`,
  "/customer-groups", ids.group && `/customer-groups/${ids.group}`,
  "/promotions", ids.promotion && `/promotions/${ids.promotion}`,
  "/campaigns", ids.campaign && `/campaigns/${ids.campaign}`,
  "/price-lists", ids.priceList && `/price-lists/${ids.priceList}`,
  "/settings/store", "/settings/profile",
  "/settings/users", ids.user && `/settings/users/${ids.user}`,
  "/settings/regions", ids.region && `/settings/regions/${ids.region}`,
  "/settings/tax-regions", ids.taxRegion && `/settings/tax-regions/${ids.taxRegion}`,
  "/settings/return-reasons", "/settings/refund-reasons",
  "/settings/sales-channels", ids.salesChannel && `/settings/sales-channels/${ids.salesChannel}`,
  "/settings/locations", ids.location && `/settings/locations/${ids.location}`,
  "/settings/locations/shipping-profiles", ids.profile && `/settings/locations/shipping-profiles/${ids.profile}`,
  "/settings/locations/shipping-option-types", ids.optionType && `/settings/locations/shipping-option-types/${ids.optionType}`,
  "/settings/product-tags", ids.tag && `/settings/product-tags/${ids.tag}`,
  "/settings/product-types", ids.type && `/settings/product-types/${ids.type}`,
  "/settings/publishable-api-keys", ids.pk && `/settings/publishable-api-keys/${ids.pk}`,
  "/settings/secret-api-keys", ids.sk && `/settings/secret-api-keys/${ids.sk}`,
  "/settings/workflows", ids.workflow && `/settings/workflows/${ids.workflow}`,
  "/settings/translations",
].filter(Boolean)

let failed = 0
for (const route of routes) {
  problems = []
  await page.goto(BASE + "/app" + route, { waitUntil: "networkidle" }).catch((e) => problems.push(`goto: ${e.message}`))
  await page.waitForTimeout(700)
  const heading = await page.getByRole("heading").first().textContent({ timeout: 3000 }).catch(() => null)
  if (!heading) problems.push("no heading rendered")
  if (problems.length) {
    failed++
    console.log(`FAIL ${route}`)
    for (const p of [...new Set(problems)]) console.log(`     ${p}`)
  } else console.log(`ok   ${route}  (${heading.trim().slice(0, 40)})`)
}
console.log(`\n${routes.length - failed}/${routes.length} pages without errors`)
await browser.close()
process.exit(failed ? 1 : 0)
