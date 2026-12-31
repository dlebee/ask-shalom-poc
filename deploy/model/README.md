# An open model on a machine of yours

For OpenCode's sessions in Ask Shalom: Ollama in a Kevaso silo, over HTTPS and behind a key. `silo.yaml` says what is in it.

| Part | What it does |
| --- | --- |
| Kevaso's Ingress | the public side: HTTPS, with a certificate from Let's Encrypt |
| Caddy, in the silo | asks for the key, and lets only the use of models through. The Ingress can't check a key, and Ollama has none |
| Ollama, in the silo | runs the models. Only Caddy reaches it |

It needs a public name that leads to the worker, an issuer called `letsencrypt`, and an ingress class called `public` that may use
the name. Without such a class, on a worker that has the docker runtime:

```bash
kvo ingress install --class public --public --host models.example.com=ask-shalom-model
```

On one that hasn't, `ingress.yaml` has the same in a small VM:

```bash
sed 's/@HOST@/worker-1/; s/@NAME@/models.example.com/' ingress.yaml | kvo apply -f -
```

Then the model server, with the models it should have. They take a while to download:

```bash
KVO_CONFIG=~/.kevaso/config.yaml ./up.sh worker-1 models.example.com gpt-oss:20b
```

Add it to Ask Shalom, from the root of this repo. The key goes from the silo into this Mac's keychain:

```bash
kvo exec silo model -n ask-shalom-model -- cat /etc/model/key | go run ./cmd/model-server "My server" https://models.example.com
```

And take it all away:

```bash
kvo delete silo model -n ask-shalom-model
kvo delete ingress model -n ask-shalom-model
```

Without a GPU it is slow: with 4 older cores gpt-oss:20b reads about 30 tokens a second and writes 7. OpenCode's first message
has 4,000 tokens to read, so that takes minutes. A machine with a GPU needs none of this silo: any server that speaks OpenAI's protocol
will do, by its address and key.
