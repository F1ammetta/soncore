# soncore.net landing page

Plain HTML + CSS, no build step, no JavaScript, no external requests. The page
is part of the repository and is licensed under the same AGPL-3.0 terms as the
server.

## Deploy

```bash
sudo install -d -m 755 /var/www/soncore.net
sudo rsync -a --delete site/ /var/www/soncore.net/
sudo install -m 644 deploy/nginx-soncore.net.conf /etc/nginx/sites-available/soncore.net.conf
sudo ln -sfn /etc/nginx/sites-available/soncore.net.conf /etc/nginx/sites-enabled/soncore.net.conf
sudo nginx -t && sudo systemctl reload nginx
```

`soncore.net` and `www.soncore.net` share the Cloudflare origin certificate
(`*.soncore.net`), so there is no ACME step. `www` and HTTP redirect to the
apex over HTTPS.

## Editing

- Copy: `docs/WEBSITE.md` is the source of truth; keep both in sync.
- Logo: the master is `assets/logo.png` plus the `assets/logo.svg` wrapper
  (edit the wrapper if you switch to a pure SVG mark). Replace them, run
  `make logo`, then redeploy: it refreshes the app icons, the site assets and
  the OG image in one go.
- Screenshots: not used yet; the hero mock is CSS so the page stays lightweight
  and self-contained. If real screenshots are added, put them under
  `site/assets/` and keep the total page weight small.
