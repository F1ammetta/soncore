# soncore.net landing page

Plain HTML + CSS, no build step, no JavaScript, no external requests. The page
is part of the repository and is licensed under the same AGPL-3.0 terms as the
server.

The published directory is this folder minus `README.md` and the unused
rasterizer sources (`assets/logo.png`, `assets/og.svg`,
`assets/icons/icon-512.png`):

```
index.html        the page
styles.css        the stylesheet
robots.txt        crawler policy (search + AI agents explicitly allowed)
sitemap.xml       one URL, the apex
llms.txt          short, structured summary for AI assistants
llms-full.txt     the full page copy as Markdown, for ingestion
assets/           icon-32/48/180/192, og.png, screenshots
```

## Deploy

```bash
sudo install -d -m 755 /var/www/soncore.net
sudo rsync -a --delete \
  --exclude README.md \
  --exclude assets/logo.png \
  --exclude assets/og.svg \
  --exclude assets/icons/icon-512.png \
  site/ /var/www/soncore.net/
sudo rm -f /var/www/soncore.net/assets/logo.png \
  /var/www/soncore.net/assets/og.svg \
  /var/www/soncore.net/assets/icons/icon-512.png
sudo install -m 644 deploy/nginx-soncore.net.conf /etc/nginx/sites-available/soncore.net.conf
sudo ln -sfn /etc/nginx/sites-available/soncore.net.conf /etc/nginx/sites-enabled/soncore.net.conf
sudo nginx -t && sudo systemctl reload nginx
```

`soncore.net` and `www.soncore.net` share the Cloudflare origin certificate
(`*.soncore.net`), so there is no ACME step. `www` and HTTP redirect to the
apex over HTTPS.

## Editing

- Copy: `docs/WEBSITE.md` is the source of truth; keep both in sync.
- If the copy changes, update `llms.txt` and `llms-full.txt` too, otherwise AI
  answers drift from the page.
- Logo: the master is `assets/logo.png`; `assets/logo.svg` is only the wrapper
  the rasteriser reads (it points at the PNG). Replace the PNG, run
  `make logo`, then redeploy: it refreshes the app icons, the site assets and
  the OG image in one go. The header/footer use `icon-48.png`; the 512 master is
  not published.
- Screenshots: the three images under `site/assets/screens/` are lazy-loaded
  proof of the real UI. Keep them at 1280×800 JPEG, and keep the total under
  ~300 KB; the hero mock remains CSS.
- Cache-bust changed files (`?v=N` on styles, screenshots and the OG card).
  Cloudflare caches CSS for 4 hours and `/assets/` for a year, even when the
  origin says no-cache, so a new query string is the deploy-safe key.

## Validating a deploy

```bash
curl -s https://soncore.net/robots.txt | head
curl -s https://soncore.net/sitemap.xml
curl -sI https://soncore.net/ | grep -i 'cache-control\|x-content-type\|content-security'
curl -s https://soncore.net/ | python3 -c 'import sys,re,json; \
  h=sys.stdin.read(); print(re.search(r"<title>(.*?)</title>",h,re.S).group(1)); \
  [json.loads(m) for m in re.findall(r"<script type=\"application/ld\+json\">(.*?)</script>",h,re.S)]; \
  print("json-ld ok")'
```
