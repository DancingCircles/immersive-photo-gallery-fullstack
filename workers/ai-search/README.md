# Gallery AI search

The gallery searches the local snapshot while typing. Press Enter to submit a single query to the Worker. The public endpoint accepts POST /search with a JSON query string field. It returns ranked public work IDs. Failure or throttling leaves local search available.

Pages and the Worker read shared/catalog directly. Beyond 48 entries the first call sees only distinct tags, orientations and photographers. The Worker matches those facets locally and reads up to 12 descriptions. The GitHub Pages workflow deploys the Worker from the same commit before publishing the static site. First pass sends a compact catalogue. A second pass can inspect descriptions of up to 12 candidates. No image bytes or Go services are required.

Use Node 24 and Wrangler 4 from this directory. Run `node --test search.test.mjs` and `wrangler deploy --dry-run` before deployment. Configure DEEPSEEK_API_KEY with Wrangler secrets only. Set the GitHub Actions variable GALLERY_SEARCH_URL to the deployed HTTPS URL including /search. Pages requires a rebuild if that URL changes.

One SQLite Durable Object coordinates the limits across regions. Each IP can submit 3 requests per minute and 20 per 24 hours, including cache hits. The shared allowance is 300 model attempts per 24 hours, including failed requests, in fixed windows starting at first use. This is a call cap, not a currency budget. Results are cached for 24 hours by snapshot and normalized query. Concurrent identical submissions share one search. Only digests, counts, expiration times and public IDs are persisted. Origin checks are not authentication.

Do not include credentials or personal information in queries. Submitted text is processed by Cloudflare and, on a cache miss, sent to DeepSeek.

For the automatic release, configure CLOUDFLARE_API_TOKEN as a GitHub Actions repository secret with Workers Scripts write access on the target account, and CLOUDFLARE_ACCOUNT_ID as a repository variable. The deployment verifies the release SHA via an OPTIONS request before publishing Pages. It leaves the existing DeepSeek secret in Cloudflare.
