# Integration: notes

What the integration pass wired together, what it changed on machines, how long each step takes,
and the decisions left for the owner.

## Changed on the personal workers (Docker forward fix)

Docker on both personal workers (personal-w1 147.135.11.54 = ns100909, personal-w2 147.135.15.26 =
ns100976) has `filter FORWARD policy DROP`, which dropped silo traffic routed between hosts
(NOTES-kevaso.md). On 2026-12-27 two rules were added to `DOCKER-USER` on **each** worker, tagged
with the comment `askshalom-poc`:

```
-A DOCKER-USER -i kvbr0 -o kevaso0 -m comment --comment askshalom-poc -j ACCEPT
-A DOCKER-USER -i kevaso0 -o kvbr0 -m comment --comment askshalom-poc -j ACCEPT
```

`kvbr0` is Kevaso's silo bridge, `kevaso0` its host-to-host tunnel; nothing else is accepted.
`DOCKER-USER` was empty before. The full `iptables-save` from before the change is on each worker in
`/tmp/iptables-before-askshalom.txt` (lost on reboot). The rules are not saved, so a reboot removes
them too. To remove them by hand, on each worker:

```bash
sudo iptables -D DOCKER-USER -i kvbr0 -o kevaso0 -m comment --comment askshalom-poc -j ACCEPT
```

```bash
sudo iptables -D DOCKER-USER -i kevaso0 -o kvbr0 -m comment --comment askshalom-poc -j ACCEPT
```

Check: `sudo iptables -S DOCKER-USER` prints only `-N DOCKER-USER`.

The real fix belongs in Kevaso (its host firewall adds this when Docker is present); see Kevaso gaps
in NOTES-kevaso.md.
