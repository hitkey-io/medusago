// Captures how the libraries behind Express 5 match and parse requests, for
// the Go tests of packages/core/framework/src/http:
//
//   node scripts/extract-express-vectors.mjs > packages/core/framework/src/http/testdata/express-vectors.json
//
// - router: path-to-regexp 8 as the router 2 layers use it (loosened path,
//   sensitive false, trailing true, end true for routes / false for use, the
//   router's decodeParam)
// - finder: path-to-regexp 9 as RoutesFinder uses it (toExpressPath, default
//   options)
// - mime: the Content-Type send 1 (express.static) sets per extension
//
// Requires reference/medusa installed (REF overrides its location).
import { createRequire } from "node:module"
import path from "node:path"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
const ref = process.env.REF || path.join(here, "../reference/medusa")
const require = createRequire(path.join(ref, "package.json"))
const routerRequire = createRequire(require.resolve("router"))

const p2r8 = routerRequire("path-to-regexp")
const p2r9 = await import(require.resolve("path-to-regexp"))
const Layer = routerRequire("./lib/layer.js")
const mime = createRequire(require.resolve("send"))("mime-types")
const mimeDb = createRequire(require.resolve("send"))("mime-db")

function toExpressPath(matcher) {
  let index = 0
  return matcher.replace(/(?<!\{)\*(?![A-Za-z_$])/g, () => `{*splat${index++}}`)
}

const paths = [
  "/",
  "/admin",
  "/admin/",
  "/admin/products/:id",
  "/admin/products/:id/variants/:variant_id",
  "/admin/products/*",
  "/admin/products/*/variants/*",
  "/admin*",
  "/admin{*splat}",
  "/store/customers/me*",
  "/store/customers/me{*splat}",
  "/admin/views/{*splat}/configurations{*splat}",
  "/admin/views/*/configurations*",
  "/admin/fulfillment-sets/{*splat}/service-zones/{*splat}",
  "/auth/:actor_type/:auth_provider",
  "/hooks/payment/:provider",
  "/:a-:b",
  "/:a.:b",
  "/:a..:b",
  "/file.:ext",
  "/x/:id.json",
  "/{:id}",
  "/users{/:id}/delete",
  "/a/*b/c",
  "/*path",
  "/:foo/*bar",
  "/*a/*b",
  "/a/*b.json",
  "/café",
  "/a\\(b\\)",
  '/:"quoted name"',
  "/static",
  "/app",
  "/x/*0",
  "/{*rest}",
  // Express 4 syntax that path-to-regexp 8/9 reject
  "/:id?",
  "/products/:id(\\d+)",
  "/a+",
  "/a(b)",
  "/:",
  "/a{",
  "/a}",
  "/a\\",
  "/:a:b",
  "/a[b]",
  "/a!",
  '/:"x',
]

const inputs = [
  "/",
  "//",
  "/admin",
  "/admin/",
  "/admin//",
  "/ADMIN",
  "/Admin/Products/P1",
  "/adminx",
  "/admin/products",
  "/admin/products/",
  "/admin/products/p1",
  "/admin/products/p1/",
  "/admin/products/p1/variants",
  "/admin/products/p1/variants/v1",
  "/admin/products/p1/variants/v1/extra",
  "/admin/products/p%201",
  "/admin/products/%E2%82%AC",
  "/admin/products/%FF",
  "/admin/products/%2F",
  "/admin/products/a%2Fb/variants/c",
  "/admin/products-tags",
  "/store/customers/me",
  "/store/customers/meabc",
  "/store/customers/me/addresses",
  "/admin/views/products/configurations",
  "/admin/views/products/configurations/c1",
  "/admin/views/a/b/configurations",
  "/admin/fulfillment-sets/fs1/service-zones/sz1",
  "/auth/user/emailpass",
  "/auth/user/emailpass/callback",
  "/hooks/payment/stripe_stripe",
  "/foo-bar",
  "/foo-bar-baz",
  "/foo.bar",
  "/foo.bar.baz",
  "/foo..bar",
  "/file.json",
  "/x/1.json",
  "/x/1.json.json",
  "/users/delete",
  "/users/42/delete",
  "/a/x/c",
  "/a/x/y/c",
  "/a/c",
  "/a/b.json",
  "/a/x/y.json",
  "/café",
  "/CAFÉ",
  "/caf%C3%A9",
  "/a(b)",
  "/static",
  "/static/",
  "/static/a.png",
  "/app",
  "/app/",
  "/app/orders",
  "/x/0",
  "/x/abc",
  "/x",
  "/q/w/e",
]

function settle(fn) {
  try {
    return { value: fn() }
  } catch (e) {
    return { error: e.message }
  }
}

const router = []
const routerPaths = [...new Set(paths.flatMap((p) => [p, toExpressPath(p)]))]
for (const p of routerPaths) {
  for (const end of [true, false]) {
    const entry = { path: p, end }
    const layer = settle(() => new Layer(p, { sensitive: false, strict: false, end }, () => {}))
    if (layer.error) {
      entry.error = layer.error
      router.push(entry)
      continue
    }
    if (p !== "/" || end) {
      const loosened = p === "/" ? p : String(p).replace(/\/+$/, "")
      const re = p2r8.pathToRegexp(loosened, { sensitive: false, end, trailing: true })
      entry.source = re.regexp.source
      entry.flags = re.regexp.flags
      entry.keys = re.keys.map((k) => ({ type: k.type, name: k.name }))
    }
    entry.matches = []
    for (const input of inputs) {
      const r = settle(() => layer.value.match(input))
      if (r.error) {
        entry.matches.push({ input, error: r.error })
      } else if (r.value === false) {
        entry.matches.push({ input, match: false })
      } else {
        entry.matches.push({
          input,
          match: true,
          path: r.value.path,
          params: Object.entries(r.value.params),
        })
      }
    }
    router.push(entry)
  }
}

const finder = []
for (const p of paths) {
  const expressPath = toExpressPath(p)
  const entry = { path: p, expressPath }
  const re = settle(() => p2r9.pathToRegexp(expressPath))
  if (re.error) {
    entry.error = re.error
    finder.push(entry)
    continue
  }
  entry.source = re.value.regexp.source
  entry.flags = re.value.regexp.flags
  entry.matches = inputs.map((input) => ({ input, match: re.value.regexp.test(input) }))
  finder.push(entry)
}

const toExpress = [
  "/admin/products/*/variants/*",
  "/admin*",
  "/admin/products/:id",
  "/admin/{*rest}",
  "/admin/*rest",
  "/x/*0",
  "/*",
  "*",
  "/a/*$b",
  "/a/**",
  "{/*}",
].map((p) => [p, toExpressPath(p)])

const extensions = new Set()
for (const type of Object.values(mimeDb)) {
  for (const ext of type.extensions ?? []) {
    extensions.add(ext)
  }
}
const contentTypes = {}
for (const ext of [...extensions].sort()) {
  contentTypes[ext] = mime.contentType("." + ext)
}

// qs as loaders/api.ts parses the query string and as body-parser 2
// (urlencoded, extended) parses a form body.
const qs = require("qs")
const qsInputs = [
  "",
  "?a=1",
  "fields=id%2Cname&limit=1000",
  "id=a&id=b",
  "id[]=a&id[]=b",
  "created_at[$gte]=2020&created_at[$lt]=x",
  "a[1]=b&a[0]=c",
  "a[20]=b",
  "a[21]=b",
  "a[50]=x",
  "a[21]=x&a[1]=y",
  "a[99]=x",
  "a[100]=x",
  "a[101]=x",
  "$and[0][q]=x&$and[1][id]=y",
  "a=b&a[c]=d",
  "q=a+b",
  "flag",
  "a[b][c][d][e][f][g]=1",
  "a[b][c][d][e][f]=1",
  "a[]=1&a[x]=2",
  "a[0]=1&a=2",
  "x[y]z=1",
  "a[0]=1&a[x]=2",
  "a[]=1&a[1]=2",
  "%E0%A4%A=1",
  "a=%FF",
  "a=%E2%82%AC",
  "a[__proto__]=1",
  "__proto__[a]=1",
  "toString=1",
  "a[toString]=1",
  "constructor[prototype]=1",
  "hasOwnProperty=1&b=2",
  "a.b=1",
  "a[=1",
  "[]=1",
  "a[0][b]=1&a[0][c]=2",
  "a%5Bb%5D=1",
  "a%5bb%5d=1",
  "a[b[c]]=1",
  "a[[]b=1",
  "a]=1",
  "=1",
  "a=1&&b=2",
  "a==1",
  "a=1=2",
  "fields=*items,+id",
  "a[]=1&a[]=2&a[]=3",
  "a[]=&a[]=x",
  "a[0]=&a[1]=",
  "filters[q]=foo&filters[$or][0][id]=1&filters[$or][1][handle]=x",
  "a[1]=x&a[]=y",
  "a=1&a[]=2",
  "a[]=1&a=2",
  "a[b]=1&a=2",
  "%=1",
  "a=%",
  "a=%2",
  "a+b=c+d",
  "a%20b=c%20d",
  "expand=items.variant,items.variant.product",
  "order=-created_at",
  "limit=10&offset=0",
  "a[0][0]=1",
  "a[][b]=1",
  "a[b][]=1&a[b][]=2",
]
const qsVectors = qsInputs.map((input) => {
  const out = { input }
  for (const [name, options] of [
    ["query", { arrayLimit: Infinity }],
    ["body", { allowPrototypes: true, arrayLimit: 100, depth: 32, parameterLimit: 1000, strictDepth: true }],
  ]) {
    try {
      out[name] = JSON.stringify(qs.parse(input, options))
    } catch (e) {
      out[name + "Error"] = e.message
    }
  }
  return out
})

// An Express 5 app built like the ApiLoader (a router mounted on the app,
// the error handler after it on the app), and the responses it gives.
const express = require("express")
function buildApp() {
  const app = express()
  app.use((req, res, next) => {
    res.setHeader("X-Before", "1")
    next()
  })
  const router = express.Router()
  app.use(router)
  app.use((err, req, res, next) => {
    res.status(err.status || err.statusCode || 500).json({ message: err.message })
  })
  router.use("/store", (req, res, next) => {
    if (req.query.fail) {
      return next(new Error("middleware failed"))
    }
    next()
  })
  router.get("/store/products/:id", (req, res) => res.json({ params: req.params }))
  router.post("/store/products/:id", (req, res) => res.json({ created: req.params.id }))
  router.delete("/store/products/:id", (req, res) => res.status(204).end())
  router.get("/files/{*splat}", (req, res) => res.json({ params: req.params }))
  router.use(/^\/re\/(a|b)/, (req, res, next) => {
    res.setHeader("X-Re", req.params[0])
    next()
  })
  router.get("/re/a/x", (req, res) => res.json({ ok: true }))
  router.get("/re/ab", (req, res) => res.json({ ok: true }))
  router.all("/all", (req, res) => res.send(req.method))
  router.get("/throws/:id", () => {
    throw Object.assign(new Error("teapot"), { status: 418 })
  })
  app.get("/health", (req, res) => res.send("OK"))
  return app
}

const requests = [
  ["GET", "/store/products/p1"],
  ["GET", "/STORE/Products/p1/"],
  ["HEAD", "/store/products/p1"],
  ["OPTIONS", "/store/products/p1"],
  ["OPTIONS", "/health"],
  ["OPTIONS", "/all"],
  ["OPTIONS", "/nothing"],
  ["PUT", "/store/products/p1"],
  ["GET", "/store/products/%FF"],
  ["GET", "/store/products/p%201"],
  ["GET", "/store/products/p1?fail=1"],
  ["GET", "/nope"],
  ["HEAD", "/nope"],
  ["GET", "/files/a/b%2Fc"],
  ["GET", "/files/"],
  ["GET", "/files"],
  ["GET", "/re/a/x"],
  ["GET", "/re/ab"],
  ["GET", "/all"],
  ["PATCH", "/all"],
  ["DELETE", "/store/products/p1"],
  ["GET", "/throws/1"],
  ["GET", "/health"],
]

const server = buildApp().listen(0)
await new Promise((resolve) => server.once("listening", resolve))
const { port } = server.address()
const http = await import("node:http")
const keptHeaders = ["allow", "content-type", "content-length", "x-content-type-options", "content-security-policy", "x-re", "x-before", "etag", "x-powered-by"]
const app = []
for (const [method, url] of requests) {
  const res = await new Promise((resolve, reject) => {
    const req = http.request({ port, method, path: url }, (r) => {
      let body = ""
      r.setEncoding("utf8")
      r.on("data", (c) => (body += c))
      r.on("end", () => resolve({ status: r.statusCode, headers: r.headers, body }))
    })
    req.on("error", reject)
    req.end()
  })
  const headers = {}
  for (const h of keptHeaders) {
    if (res.headers[h] !== undefined) headers[h] = res.headers[h]
  }
  app.push({ method, url, status: res.status, headers, body: res.body })
}
server.close()

// The body parsers of bodyparser.ts (body-parser 2: json, text, urlencoded
// extended, req.body ??= {} first) and the bodies they produce.
const zlib = await import("node:zlib")
function buildBodyApp() {
  const app = express()
  for (const parser of [
    express.json(),
    express.text(),
    express.urlencoded({ extended: true }),
  ]) {
    app.use((req, res, next) => {
      req.body ??= {}
      return parser(req, res, next)
    })
  }
  app.all("/echo", (req, res) => res.json({ body: req.body ?? null, type: typeof req.body }))
  app.use((err, req, res, next) => {
    res.status(err.status || 500).json({ message: err.message })
  })
  return app
}
const json = "application/json"
const form = "application/x-www-form-urlencoded"
const text = "text/plain"
const big = JSON.stringify({ a: "x".repeat(200 * 1024) })
const bodyCases = [
  ["json", json, null, Buffer.from('{"a":1,"b":[true,null]}')],
  ["json empty", json, null, Buffer.alloc(0)],
  ["json whitespace", json, null, Buffer.from("   ")],
  ["json strict", json, null, Buffer.from("true")],
  ["json strict space", json, null, Buffer.from("  12")],
  ["json invalid", json, null, Buffer.from('{"a":')],
  ["json latin1", json + "; charset=latin1", null, Buffer.from("{}")],
  ["json utf-16le", json + "; charset=utf-16le", null, Buffer.from('{"a":"é"}', "utf16le")],
  ["json gzip", json, "gzip", zlib.gzipSync('{"z":"gzip"}')],
  ["json deflate", json, "deflate", zlib.deflateSync('{"z":"deflate"}')],
  ["json br", json, "br", zlib.brotliCompressSync('{"z":"br"}')],
  ["json zstd", json, "zstd", zlib.zstdCompressSync('{"z":"zstd"}')],
  ["json GZIP upper", json, "GZIP", zlib.gzipSync('{"z":"GZIP"}')],
  ["json compress", json, "compress", Buffer.from("{}")],
  ["json gzip invalid", json, "gzip", Buffer.from("hello")],
  ["json deflate invalid", json, "deflate", Buffer.from("hello")],
  ["json gzip truncated", json, "gzip", zlib.gzipSync('{"z":"gzip truncated"}').subarray(0, 15)],
  ["json too large", json, null, Buffer.from(big)],
  ["json gzip too large", json, "gzip", zlib.gzipSync(big)],
  ["json vendor", "application/vnd.api+json", null, Buffer.from('{"v":1}')],
  ["urlencoded", form, null, Buffer.from("a[b]=1&c=2&c=3&d[]=x")],
  ["urlencoded empty", form, null, Buffer.alloc(0)],
  ["urlencoded latin1", form + "; charset=iso-8859-1", null, Buffer.from("a=%E9&b=é", "latin1")],
  ["urlencoded utf-16", form + "; charset=utf-16", null, Buffer.from("a=1")],
  ["urlencoded deep", form, null, Buffer.from("a" + "[b]".repeat(40) + "=1")],
  ["urlencoded depth 32", form, null, Buffer.from("a" + "[b]".repeat(32) + "=1")],
  ["urlencoded many", form, null, Buffer.from(Array.from({ length: 1001 }, (_, i) => "k" + i + "=1").join("&"))],
  ["urlencoded proto", form, null, Buffer.from("toString=1&a[hasOwnProperty]=2")],
  ["urlencoded array 150", form, null, Buffer.from("a[150]=x&" + Array.from({ length: 160 }, (_, i) => "k" + i + "=1").join("&"))],
  ["text", text, null, Buffer.from("hello")],
  ["text latin1", text + "; charset=latin1", null, Buffer.from([0x63, 0x61, 0x66, 0xe9])],
  ["text windows-1252", text + "; charset=windows-1252", null, Buffer.from([0x80, 0x41])],
  ["text unknown charset", text + "; charset=foo", null, Buffer.from("x")],
  ["text invalid utf-8", text, null, Buffer.from([0xff, 0xfe, 0x41, 0xe2, 0x82, 0x42, 0xf0, 0x9f, 0x98])],
  ["no content type", null, null, Buffer.from("hello")],
  ["no body", null, null, null],
]
const bodyServer = buildBodyApp().listen(0)
await new Promise((resolve) => bodyServer.once("listening", resolve))
const bodyPort = bodyServer.address().port
const bodies = []
for (const [name, type, encoding, payload] of bodyCases) {
  const headers = {}
  if (type) headers["content-type"] = type
  if (encoding) headers["content-encoding"] = encoding
  if (payload) headers["content-length"] = payload.length
  const res = await new Promise((resolve, reject) => {
    const req = http.request({ port: bodyPort, method: payload ? "POST" : "GET", path: "/echo", headers }, (r) => {
      let body = ""
      r.setEncoding("utf8")
      r.on("data", (c) => (body += c))
      r.on("end", () => resolve({ status: r.statusCode, body }))
    })
    req.on("error", reject)
    req.end(payload ?? undefined)
  })
  bodies.push({ name, type, encoding, payload: payload ? payload.toString("base64") : null, status: res.status, response: res.body })
}
bodyServer.close()

process.stdout.write(
  JSON.stringify({ router, finder, toExpressPath: toExpress, contentTypes, app, qs: qsVectors, bodies }, null, 1) + "\n"
)
