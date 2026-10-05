# Manual deployment workflow setup

This is the one-time setup for `.github/workflows/ci-deploy.yml`. After it is
complete, **Run workflow** on `main` runs CI and deploys that exact commit to
the existing `/opt/amari` Compose stack after the checks pass. Pushes to
`main` run CI without deploying. Application secrets remain only in
`/opt/amari/.env.production`; GitHub receives only an SSH credential.

The deployment account is separate from normal root access, and its key is
restricted to `deploy <git-sha>`. It must still be in the Docker group because
this installation uses the rootful Docker daemon. Docker-group membership is
effectively privileged, so keep both sides of this key deployment-only.

## 1. Land the deployment files

Push this change to GitHub, then perform the last manual code update as root:

```bash
ssh root@<droplet-ip>
cd /opt/amari
git pull --ff-only
```

The push runs CI without deploying, so finish the setup below before using
**Run workflow** for the first time.

## 2. Create the Actions SSH key

On your local machine, create a new key used only for GitHub Actions. Do not
reuse the droplet's outbound read-only GitHub deploy key.

```bash
ssh-keygen -t ed25519 -C "amari-github-actions" -f ./amari_actions -N ""
```

Keep both files until setup is verified. `amari_actions` becomes a GitHub
secret; `amari_actions.pub` goes on the droplet.

## 3. Create the droplet deployment account

Run as root on the droplet:

```bash
command -v docker git curl gzip flock
docker compose version

useradd --create-home --shell /bin/bash amari-deploy
usermod --append --groups docker amari-deploy

install -d -o amari-deploy -g amari-deploy -m 700 /home/amari-deploy/.ssh
install -d -o amari-deploy -g amari-deploy -m 700 /var/lib/amari-deploy
install -d -o amari-deploy -g amari-deploy -m 700 /backups/amari-deploy
chown -R amari-deploy:amari-deploy /opt/amari
chmod 600 /opt/amari/.env.production

install -o root -g root -m 755 \
  /opt/amari/ops/amari-deploy-entrypoint \
  /usr/local/sbin/amari-deploy-entrypoint
chmod 755 /opt/amari/scripts/deploy-production.sh
```

Copy the existing outbound repository deploy key and SSH alias from root to
the new account. This key only lets the droplet fetch this repository:

```bash
install -o amari-deploy -g amari-deploy -m 600 \
  /root/.ssh/amari_deploy /home/amari-deploy/.ssh/amari_deploy
install -o amari-deploy -g amari-deploy -m 600 \
  /root/.ssh/config /home/amari-deploy/.ssh/config
```

If root's SSH config contains unrelated hosts or keys, create a minimal
`/home/amari-deploy/.ssh/config` instead:

```text
Host github.com-amari
    HostName github.com
    User git
    IdentityFile ~/.ssh/amari_deploy
    IdentitiesOnly yes
```

Put the contents of local `amari_actions.pub` after the options below in
`/home/amari-deploy/.ssh/authorized_keys` as one line:

```text
restrict,command="/usr/local/sbin/amari-deploy-entrypoint" ssh-ed25519 AAAA... amari-github-actions
```

Then secure and test the account:

```bash
chown amari-deploy:amari-deploy /home/amari-deploy/.ssh/authorized_keys
chmod 600 /home/amari-deploy/.ssh/authorized_keys
sudo -u amari-deploy -H git -C /opt/amari fetch origin main
sudo -u amari-deploy -H docker ps
```

Do not delete or change the normal root login. It remains the recovery path if
the restricted deployment command itself needs repair.

## 4. Pin the droplet host key

Do not have Actions accept a host key discovered during a deployment. Capture
it now and compare its fingerprint with the key on the droplet.

On the droplet:

```bash
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
```

On your local machine:

```bash
ssh-keyscan -t ed25519 <droplet-ip> > amari_known_hosts
ssh-keygen -lf amari_known_hosts
```

The SHA256 fingerprints must match. If SSH uses a hostname, repeat
`ssh-keyscan` with that exact hostname because the known-hosts entry must
match `PRODUCTION_HOST`.

## 5. Configure GitHub

In the repository, open **Settings → Environments** and create an environment
named `production`. Set its deployment URL to `https://amari.study`. Add
required reviewers if releases should need a second approval after the manual
workflow trigger.

Under the environment's variables and secrets, add:

| Kind | Name | Value |
| --- | --- | --- |
| Variable | `PRODUCTION_HOST` | Droplet IP or SSH hostname |
| Variable | `PRODUCTION_USER` | `amari-deploy` |
| Secret | `PRODUCTION_SSH_PRIVATE_KEY` | Entire local `amari_actions` private key |
| Secret | `PRODUCTION_KNOWN_HOSTS` | Entire verified `amari_known_hosts` line |

Environment-level values are preferred because only the production job can
read them. No `.env.production` values belong in GitHub.

Under **Settings → Branches**, protect `main` and require these checks before
merging:

- `Backend tests`
- `Frontend checks and tests`
- `Analyzer image and tests`
- `Generated code and deployment policy`

Direct pushes that bypass branch protection are still tested by the workflow;
production remains unchanged until a manual workflow run passes all checks.

## 6. Verify the first deployment

From a local checkout, verify that the inbound key is restricted. This command
must fail with the "only deploy" message:

```bash
ssh -i ./amari_actions amari-deploy@<droplet-ip> status
```

In GitHub, open **Actions → CI and manual production deploy → Run workflow** on
`main`. A successful run ends with `release <sha> is healthy`.

Verify on the droplet and publicly:

```bash
cat /var/lib/amari-deploy/current-release
docker compose -f /opt/amari/docker-compose.production.yml \
  --env-file /opt/amari/.env.production ps
curl -fsS https://amari.study/healthz
```

The file and JSON response must contain the same full commit SHA, and the
stateful/runtime services should be healthy. Then delete the unencrypted local
private-key file after confirming it is stored in your password manager or
other secure recovery store.

## Operation and recovery

- Normal release: merge or push to `main`, then run the workflow manually on
  `main` and watch its CI and deploy jobs.
- Retry/redeploy: run the workflow manually on `main`.
- CI/build/migration failure: the old application remains running.
- Health failure: the script restores the previous application images and
  leaves the failed workflow visible for diagnosis.
- Schema: migrations are never rolled back automatically. They must remain
  compatible with the prior application release.
- Backups: when Goose reports a pending migration, the deploy writes a dump to
  `/backups/amari-deploy` before applying it. These deploy backups are retained
  for 14 days; the separate nightly backups are untouched.
- Locking: GitHub and `/var/lib/amari-deploy/deploy.lock` both serialize
  releases. Never remove the lock file merely because it exists; `flock`
  releases the lock automatically when the process exits.

For emergency inspection, log in as root and use the log commands in
`DEPLOY.md`. Avoid `git pull` after the first workflow deployment because the
production checkout is intentionally detached at the deployed SHA.
