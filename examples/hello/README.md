# hello: a two-service example

Two `nginx:alpine` containers. `web` answers with its preview ID and the URL
of its `api`, both filled in from the manifest's templates.

```sh
cd examples/hello
alm pv up            # asks to trust the manifest the first time
alm pv ls
curl https://<slug>.hello.localhost      # hello from hello/<slug> …
alm pv use hello/<slug>                  # https://hello.localhost shows it
alm pv down --volumes
```

The slug is the worktree's folder name, so every worktree of this repository
gets its own copy.

The `hits` volume is marked copyable, and `web` serves `/data.txt` from it,
so seeding can be tried by hand:

```sh
docker exec pv-hello-main-web-1 sh -c 'echo hi > /var/log/hello/data.txt'
alm pv up --data-from hello/main --stop-source   # in another worktree
curl https://<slug>.hello.localhost/data.txt     # hi
alm pv sleep hello/<slug>                        # opening its address wakes it
```
