# Ubuntu 22.04 test checklist

The manual checks for the first runs of Berth on the target: Ubuntu 22.04
with GNOME and `docker-ce`. Work top to bottom; note anything that fails
next to its item, with what you saw.

## Before you start

- [ ] Record the setup: `lsb_release -d`, `echo $XDG_SESSION_TYPE` (Ubuntu
      22.04 defaults to `wayland`; `x11` under "Ubuntu on Xorg"),
      `docker version --format '{{.Server.Version}}'`,
      `docker info --format '{{.Driver}}'`.
- [ ] Your user is in the `docker` group: `id -nG | grep -w docker`. If not:
      `sudo usermod -aG docker $USER`, log out and back in.
- [ ] Clone the repository (the tarball has no test stand) and start the
      `berth-dev` stand from its root (command below).

The stand starts `web` (nginx, port 18080), `cache` (redis with the
`cache-data` volume), `app` (built locally, bind mount `./config`, volume
`uploads`, tmpfs `/tmp`, secrets in its environment, needs `cache`) and
`logger` (a line per second, with WARN and ERROR lines in between). `cache`
has a healthcheck and `app` waits for it to be healthy and for `seed`, a
one-shot job that exits 0 after two seconds; `web` depends on `app`
optionally. `worker` (needs `cache`) sits behind the `tools` profile and
only starts by name:

```sh
docker compose -f testdata/compose/compose.yaml up -d --build                # start
docker compose -f testdata/compose/compose.yaml --profile "*" down -v        # remove at the end
```

## Install and launch

- [ ] Download `berth-linux-amd64.tar.gz` (Release, or the CI run's
      Artifacts), unpack it and run `./berth-linux-amd64/install.sh`
      without sudo. It lists three installed files and only warns about
      what is missing.
- [ ] The three files exist: `~/.local/bin/berth`,
      `~/.local/share/applications/berth.desktop` (its `Exec=` is the
      absolute path of the binary),
      `~/.local/share/icons/hicolor/256x256/apps/berth.png`.
- [ ] Berth appears in the app menu (Activities, type "Berth" or "docker")
      with its icon, and starts from there.
- [ ] The window's dock icon is Berth's, not a generic one, and the dock
      groups it under the Berth entry (StartupWMClass / Wayland app id).
- [ ] Started from a terminal (`~/.local/bin/berth`), nothing alarming is
      printed.
- [ ] Running `install.sh` again while Berth is open replaces the binary
      without "Text file busy".
- [ ] `./berth-linux-amd64/uninstall.sh` removes the three files and the
      menu entry disappears; install again for the rest of the list.

## Docker connection

- [ ] With Docker running, Berth opens on Containers and lists the stand.
- [ ] Stop Docker with its socket, so nothing restarts it behind Berth's
      back: `sudo systemctl stop docker.socket docker.service`. Berth shows
      the "Docker is not running" screen, without a crash or a spinner
      that never ends. Projects still lists the scenarios and apps, says
      Docker is not connected, and its runs, menus, Open… and New
      scenario… are disabled with that reason.
- [ ] `sudo systemctl start docker`, then Try again (or wait): Berth
      recovers and lists the containers again, and live updates work
      (start or stop a container from a terminal).
- [ ] Optional: started by a user outside the `docker` group, Berth shows
      "No access to the Docker socket".

## Containers

- [ ] `berth-dev` is one group with its project's running count; other
      containers show as standalone.
- [ ] The `berth-dev` header shows only Stop all (Start all once nothing
      runs) and a ⋯ button. Stop all, then Start all; Restart all from ⋯.
      Open project folder opens `testdata/compose` in Files; Copy compose
      file path copies the right path.
- [ ] The ⋯ menu: Restart all, Up all; the scenarios with New scenario… and Manage
      scenarios; Remove… last, red on hover. Restart all is dimmed with a reason
      when nothing runs. It stays fully on screen at the minimum window
      size and above the run panel; Esc closes it and puts focus back on
      ⋯; arrow keys move between items; opening another group's menu
      closes the first.
- [ ] Row actions on a stand container: Stop, Start, Restart, Remove (the
      confirmation names the container). Recreate it afterwards with the
      `up -d` command above.
- [ ] Remove stopped asks first and lists what it will remove.
- [ ] Action colours: Start, Start all, Up and Up all have green icons at
      rest; Restart (the row and the details screen) turns blue, Stop and
      Stop all amber and every trash button red on hover and on Tab focus;
      while a row is busy, or Docker is stopped, those buttons are grey
      like any disabled control. A green icon never sits on a running row:
      a running container shows Restart and Stop, a running group Stop
      all. On Projects, the berth-dev card with every container up shows a
      neutral Stop all and offers Up all (applies changes) in ⋯; a
      scenario whose services all run has Restart, and its Up (applies
      changes) in ⋯; in the Containers ⋯ menu, Up all and a scenario are
      green only while something of theirs is stopped.
- [ ] Filter chips (All, Running, Stopped) and search by name, image and
      port (`18080`) work.
- [ ] Hide stopped in the `berth-dev` ⋯ menu folds `seed` into a last row
      "1 stopped · Show"; the header still says "4 of 5 running" and Stop
      all has no number. Searching `seed` and the Stopped filter still show
      it. Restart Berth: still folded. Tab to Show and press Enter: the row
      opens, the focus is on `seed`, and the menu says Hide stopped again.
      With every container stopped, only the one row is left and Start all
      starts them all.
- [ ] Failed and unhealthy: `docker run -d --name berth-dev-fail
      alpine:3.20 sh -c 'exit 1'` shows a hollow red dot and `Exited (1) ·
      just now` in red; `docker run -d --name berth-dev-sick --health-cmd
      false --health-interval 2s --health-retries 1 alpine:3.20 sleep 600`
      turns to `Running · … · unhealthy` in amber within a few seconds, with
      no reload; the header of Standalone counts both. The details screens
      say the same in the same colours. `docker stop berth-dev-sick` ends as
      `Exited (137)` in grey, with a tooltip that explains it. Remove them
      with `docker rm -f berth-dev-fail berth-dev-sick`.
- [ ] With the list left open, `just now` of a stopped container turns to
      `1m ago`, `2m ago` by itself, also while no container runs.
- [ ] At the minimum window size, with a failed container far down the list,
      only the list scrolls: there is no second scrollbar beside it.
- [ ] `docker run -d --name berth-dev-loose berth-dev-app` (an image compose
      built) shows under Standalone, not in `berth-dev`; Remove… of
      `berth-dev` does not list it (cancel the dialog), and its details
      screen names no project. Remove it with `docker rm -f
      berth-dev-loose`.
- [ ] CPU and memory fill in for running containers; the port link for
      `web` opens `http://localhost:18080` in the browser.
- [ ] CPU reads `0.4% / 1600%` (cores of the machine x 100). Start
      `docker run -d --name berth-dev-limit --cpus 0.5 --memory 64m
      alpine:3.20 sh -c 'while :; do :; done'`: it shows about
      `50% / 50%` in red, with the tooltip "Near its limit: 0.5 of 0.5
      cores". `docker update --cpus 2 berth-dev-limit` turns it to
      `100% / 200%`, no longer red, within one refresh (about 5 s); its
      details screen follows within a second or two. Remove it with
      `docker rm -f berth-dev-limit`.
- [ ] The status bar shows Container CPU and Container memory, the sums of
      the rows. At the minimum window size, with the "Update: X.Y.Z" chip
      shown, it stays on one line: only the Docker address is cut, and its
      tooltip has it whole. No column of the table wraps.
- [ ] `docker compose ... up -d` or `docker stop` from a terminal updates
      the list within a second, without a manual refresh.

## Dependencies

- [ ] The `berth-dev` ⋯ menu has Dependencies; it opens the graph: `cache`,
      `seed` and `logger` on the left, `app` and `worker` (badge "profile:
      tools", "no container") in the middle, `web` on the right. Edges from
      `cache` and `seed` to `app` say "healthy" and "completed"; `app` to
      `web` is dotted (optional).
- [ ] With the graph open, take the stand down (`--profile "*" down`, keep
      the volumes) and up again (`up -d`): every service turns "no
      container", then "created", `cache` pulses while "waiting for
      health", the edges into `app` are amber and moving until met, `seed`
      ends "completed (exit 0)", and everything ends solid, with no
      reload. With "Reduce animation" on in GNOME Settings → Accessibility,
      nothing moves.
- [ ] Hover or Tab to a service: its chain stays lit, the rest dims.
      Clicking a service with a container opens its details.
- [ ] Zoom: Ctrl + mouse wheel and a touchpad pinch zoom around the
      pointer (25 %–300 %), and the page itself does not zoom; a plain
      wheel or two-finger scroll pans; a drag on the background pans with
      a grab cursor, and a drag that starts on a service does not open it.
      The corner controls (−, %, +, Fit, 100%) work; with the graph
      focused, `+`, `-`, `0`, `F` and the arrow keys do too.
- [ ] At the minimum window size the dialog fits on screen and the graph
      scales into it (Fit may go below 25 % for a large project); resize
      the window before and after zooming: it fits again only until you
      zoom or pan, and a panned graph stays in sight when the window
      shrinks. A drag that ends outside the graph does not eat the next
      click.
- [ ] With the graph open, add a service to `compose.yaml` and start it
      (`docker compose -f testdata/compose/compose.yaml up -d --no-deps
      <name>`): it appears without Reload. Remove it from the file and the
      container afterwards. Reload (the round arrow) reads the files again.
- [ ] Scale `logger` to two (`up -d --no-deps --scale logger=2 logger`) and
      `docker stop` one of them: the graph says "1 of 2 running", the
      tooltip names both, and a click opens the stopped one.
- [ ] Rename `testdata/compose/compose.yaml` for a moment and open the
      graph again: it says docker compose config failed and the graph comes
      from the container labels (only services with a container); rename it
      back. While renamed, Reload keeps the labels graph; a failed read
      shows a red line with Retry above the old graph.

## Logs of a project

- [ ] Logs in the ⋯ menu of `berth-dev` on Containers, and of its card on
      Projects: the lines of all services in the order of time, each with
      its service's name in its colour; the list at the left has every
      service, `seed` as stopped. Back returns to the screen it came from.
- [ ] Untick services, Only and All: the lines change at once and keep the
      place when scrolled up. Copy and Export .log hold the chosen ones.
- [ ] `docker restart` a service, then stop and start one: its lines go on
      without a reload, none twice. `docker compose ... up -d --scale
      logger=2` adds `logger-2` to the list.
- [ ] Expand, then Esc: the full window and back, without a jump.

## Container details

- [ ] Open `logger`. Logs: lines follow live; tail length, timestamps and
      the text filter work; WARN and ERROR lines are visible.
- [ ] Copy the visible lines; Export .log writes a file to Downloads and
      the toast names it.
- [ ] Environment of `app`: `API_TOKEN` and `DB_PASSWORD` are hidden until
      revealed; `APP_MODE` is shown.
- [ ] Mounts of `app`: the `./config` bind mount has Open folder, which
      opens it in Files; the `uploads` volume shows its mountpoint as text
      with Copy (it is under `/var/lib/docker`, root only); tmpfs `/tmp`
      is listed.
- [ ] Shell & files: Open in terminal (sh, then bash where the image has
      it) opens a terminal with an interactive `docker exec` session.
- [ ] The `docker cp` command copies and works when pasted in a terminal.
- [ ] CPU, memory, network and block I/O update while the container is
      open; a stopped container shows none.

## Images

- [ ] The list shows repository, tag, size, created and the containers
      using each image.
- [ ] The locally built `app` image shows its Dockerfile path
      (`testdata/compose/app/Dockerfile`), and Open build folder opens it.
- [ ] On a fresh `docker-ce` install (Engine 29.3 or newer; `docker info`
      shows `io.containerd.snapshotter.v1`), an image from `docker build`
      shows as built locally, not as docker.io.
- [ ] Filters (All, In use, Dangling) and search work.
- [ ] Remove dangling and removing one image ask first and say what goes.
      Try removing an image a container uses and note what Berth says.
- [ ] After a build the status bar shows the size of the build cache, a
      moment after the list, and Clean cache shows how much can go. The
      dialog says up to how much is freed, the toast how much was; the
      number is about that of `docker builder prune`, all images are still
      there, and the next build of `app` runs its steps again. A
      `docker builder prune` in a terminal refreshes the numbers too.
- [ ] With a cache of many GB, Clean cache shows that it works, the rest of
      Berth answers meanwhile, and a build that runs at the same time ends
      well.

## Volumes

- [ ] `cache-data` and `uploads` are listed with driver, mountpoint (Copy)
      and the container using each.
- [ ] Sizes appear ("Measuring size" first, then a number), also on
      `docker-ce`'s storage driver.
- [ ] Filters (All, In use, Unused) and search work; Remove unused and
      removing one volume ask first and name the volumes.

## Projects and scenarios

Needs the compose plugin: `docker compose version` prints v2 or later.

- [ ] On Containers, the `berth-dev` ⋯ menu has New scenario…; it opens the
      editor with `app`, `cache`, `logger`, `web` and `worker` (badge
      `profile: tools`). Ticking `worker` marks `cache` as
      "dependency". Save it as "Worker" with Stop the other services ticked.
- [ ] `~/.config/berth/scenarios.json` exists with the scenario, mode
      `-rw-------`, folder `drwx------` (`ls -la ~/.config/berth`).
- [ ] Take the stand down (`docker compose -f testdata/compose/compose.yaml
      --profile "*" down`): berth-dev leaves Containers, the Projects screen
      still lists "Worker".
- [ ] Up of the scenario on the Projects screen: the run panel streams compose's output and
      ends with Done; only `worker` and `cache` run (`docker compose ls`,
      `docker ps`).
- [ ] With the whole stand up again, Up "Worker" first stops `app`,
      `logger` and `web` ("Stopping the other services" in the panel), then
      starts `worker`.
- [ ] Drag the top edge of the run panel up and down, also past the window's
      edge: the output keeps following and no text gets selected. The height
      is the same after a restart. Expand (or a double click on the edge)
      fills the window up to the navigation; Esc and choosing a tab restore
      the height.
- [ ] Hide the panel (×) while a run goes on: the footer shows "Scenario
      running · Show output" and leads back to it; the run's end shows as a
      toast if the panel stays hidden.
- [ ] Stop stops `worker` only; `cache` keeps running.
- [ ] Up all from the ⋯ menu (and from the project on the Projects screen,
      once it has a scenario) starts `app`, `cache`, `logger` and `web`, not `worker`, and stops
      nothing. With `COMPOSE_PROFILES=tools` in `testdata/compose/.env`
      (remove it afterwards) it starts `worker` too.
- [ ] Reload the window (Ctrl+R in a dev build) while a run goes on: the
      footer chip leads back to it, and Up of that project stays dimmed
      until it ends.
- [ ] Up a scenario with `app` after `docker image rm berth-dev-app`: the
      panel shows the build; Cancel switches to Cancelling… at once, the run
      ends with Cancelled and leaves no `docker-compose` process (`pgrep -fa
      docker-compose`).
- [ ] A second Up or Up all of the same project while one runs is refused
      with a short message; the buttons are dimmed meanwhile.
- [ ] With Berth open, edit `scenarios.json` by hand to add a service
      `gone`, then open the Projects screen: the editor shows `gone` as
      missing, and Up says "Skipped, not in the compose files: gone". Saving
      another scenario keeps the hand edit.
- [ ] Break the JSON in `scenarios.json` and restart Berth: the Projects
      screen says the file is damaged and names it; saving a scenario does
      not overwrite it. Fix the file afterwards.
- [ ] Without the compose plugin (`sudo apt remove docker-compose-plugin`,
      reinstall afterwards), the editor and Up say `docker compose not
      found: install docker-compose-plugin`.
- [ ] Berth started from the app menu (no `.bashrc`) runs scenarios against
      the same Engine as the footer shows, also with a rootless Docker
      context.
- [ ] Delete asks first and names the scenario; the containers stay.
- [ ] Delete all scenarios… in berth-dev's ⋯ menu on Projects names every
      scenario; Delete removes them all in one go, the containers stay
      (`docker ps`), and berth-dev leaves Projects with a toast (it stays,
      without scenarios, when it was opened with Open…). During a
      run of the project the item is dimmed. Recreate the scenarios after.
- [ ] A scenario whose services all run has Restart (blue on hover) instead
      of Up: it spins until the containers are back, and the bell does not
      report them as restarted outside Berth. Up "name" (applies changes)
      is in the header's ⋯ menu then. With Stop the other services ticked
      and another service running, the row keeps a grey Up.
- [ ] Group by Folder on Projects: berth-dev sits under `berth` (the
      repository) under the folder that holds the clone, `~/…` for home;
      a Dockerfile app from `testdata/dockerfile` lands in the same
      repository, and its path reads `testdata/dockerfile/Dockerfile`
      (the tooltip and Copy give the full path). A project in a folder with
      no `.git` above it shows its parent folder with a `folder` tag; one
      right under home stands alone as its own group, never under `~`. Collapse a folder, restart Berth:
      it stays collapsed and Folder stays chosen.

## Projects: Open… and Dockerfile apps

- [ ] Every project header on Projects looks like its group on Containers:
      name, a teal `compose` badge and `N of M running`, the compose file with Copy and Open
      folder, Up all and ⋯ on the right. Only projects that were opened or
      have scenarios are listed, and the heading counts them. Same at the
      minimum window size.
- [ ] With no scenarios and no apps (rename `scenarios.json` away and
      restart), the screen explains compose projects, scenarios and
      Dockerfile apps and offers New scenario… and Open….
- [ ] Open… shows the GTK file dialog with the filter "Compose files and
      Dockerfiles"; `compose.yaml`, `docker-compose.yml`, `Dockerfile` and
      `api.Dockerfile` are listed. Cancel does nothing.
- [ ] Copy `testdata/compose` to `/tmp/berth-dev-open`, set `name:
      berth-dev-open` in its `compose.yaml` and Open it: the project is
      listed at once as `not created`, with a line that offers New
      scenario…, and no editor opens. Open it again: still one card.
      Restart Berth: it is still there, and Up all starts it. Copy the
      folder to `/tmp/berth-dev-open2` and Open that file: Berth asks
      whether it takes `berth-dev-open` over; Cancel. ⋯ → Remove from
      Projects… is dimmed during a run; after it, the card goes and the
      containers stay on Containers. Remove them
      with `docker compose -p berth-dev-open down -v --rmi local`.
- [ ] Drag `testdata/compose/compose.yaml` from Files onto the window: the
      window shows the drop outline and the project opens as with Open….
      Dropped while New scenario… is open, it goes to the editor instead,
      and Cancel keeps nothing of it.
- [ ] Open `testdata/dockerfile/Dockerfile`: the run form shows the name
      `dockerfile`, ports `8080 → 8080 tcp` and `9000 → 9000 udp`, the build
      context, and under Advanced the build args `ALPINE` and `GREETING`
      and the stages `base` and `final`. Set the name to `berth-dev-app`,
      host port `18080`: a warning names `berth-dev-web-1`. Change it to
      `18081`; the warning goes. Advanced has Publish on all interfaces,
      off.
- [ ] Show the command gives a `docker build … && docker run …` that works
      when pasted into a terminal (remove that container and image after).
      Its Build only tab gives the `docker build …` alone.
- [ ] Dockerfile: the select lists `Dockerfile` (put a `Dockerfile.dev` and
      a `docker/Dockerfile` next to it for the check, delete them after)
      and Other file…, which opens the GTK file dialog with the filter
      "Dockerfiles". Picking `Dockerfile.dev` keeps the port rows and
      offers its `EXPOSE` ports as `+ 3000/tcp` chips; the target stages and
      the build args follow it. A Dockerfile from another folder shows
      "Outside the build context", and Build & Run builds it. Change… of the
      build context opens the folder dialog and lists that folder's
      Dockerfiles.
- [ ] Build & Run: the run panel streams the build and ends with Done; on
      Containers, `berth-dev-app` has the `Dockerfile` badge and the
      Dockerfile path, and Start all or Stop all. `docker port
      berth-dev-app-app-1` shows `127.0.0.1:18081`; from another machine
      `curl http://<ubuntu-ip>:18081` gets no answer, also with `ufw`
      enabled. With Publish on all interfaces and Save & rebuild it shows
      `0.0.0.0:18081`.
- [ ] Edit run settings… of the running app: no warning for its own port
      `18081`; the name is read-only and says to remove the containers to
      rename it. During a Rebuild & restart the name and Save are disabled
      and say a run is going.
- [ ] Add the volume `berth-dev-data` → `/data` under Advanced, Save &
      rebuild, then Remove… from Containers without ticking the volumes.
      Edit run settings… refuses a new name and names `volume
      berth-dev-data`; after `docker volume rm berth-dev-data` the rename
      saves.
- [ ] Env file: with `testdata/dockerfile/.env` holding `GREETING=from
      env` and `DB_PASSWORD=x`, Advanced → Env file says "Use .env"; with it
      only in the repository root, "Use ../../.env"; nothing above the
      folder with `.git` or in your home folder is offered. Choose… opens
      the GTK file dialog. The preview hides `DB_PASSWORD` until the eye
      is clicked; a row `GREETING=row` marks the file's `GREETING`
      overridden and the row "overrides", and the container gets `row`
      (`docker exec berth-dev-app-app-1 env`). Copy into rows asks before
      replacing `GREETING` and says `DB_PASSWORD` stays in the file; with
      Include secret values ticked it warns that the value is stored in
      Berth's settings. `scenarios.json` holds the path, no value from the
      file. With a row `API_TOKEN=x`, Show the command prints
      `-e API_TOKEN`, without `x`.
- [ ] Break the `.env` with `B="unclosed s3cret` on a line: the preview
      names the line, and Build & Run says compose cannot use the env file,
      with the line and no `s3cret` anywhere.
- [ ] Rename the `.env` away and Rebuild & restart: a dialog names the
      path and Edit run settings… opens the form, where the × removes the
      link. Delete the `.env` afterwards.
- [ ] Build only of a new app (Open… a copy of `testdata/dockerfile` as
      `berth-dev-built`): the panel streams the build, no container is
      created, and Projects shows "Built just now · not running" with Run.
      Run starts the container without a build step in the panel. After
      `docker image rm berth-dev-built-app` (with the container removed),
      Run offers Build & Run instead.
- [ ] Change that Dockerfile, then ⋯ → Build image: the container keeps
      running, the panel ends with "Restart to use the new image", and the
      ⋯ menu shows that item in amber until it is clicked, which recreates
      the container (`docker ps`: a new ID, created just now). Then add a
      row in Edit run settings… and Build only: the menu offers Restart to
      apply the new settings, and after it `docker exec … env` shows the
      row. Change the Dockerfile again: the card's primary is Build & Run
      while the app is built but not running. Afterwards
      Remove… the app with its image, and the untagged image of the first
      build with `docker rmi <ID>` (`docker images --filter
      label=berth.app`).
- [ ] `touch testdata/dockerfile/Dockerfile`, then open the app's ⋯:
      Rebuild & restart says the Dockerfile or build settings changed; run
      it, the container is recreated and the hint is gone on the next open.
- [ ] Build only, then save another build arg without a run: the card
      offers Build & Run, not Run. Save the old one again, then another
      port: it offers Run.
- [ ] Edit run settings…: change the restart policy and Save & rebuild;
      `docker inspect` shows the new policy.
- [ ] On Projects, the app's primary button follows its state (Build & Run,
      Run once built without a container, Start, Stop); the line under the
      header shows the image, the port link and "Built … ago".
- [ ] Remove… asks "Remove berth-dev-app?", lists the container and the
      network, and offers "Also delete the image" only while the image is
      there; ticked, `berth-dev-app-app` goes too. From Projects the app is
      gone from the list; from Containers its settings stay on Projects.
      With `docker run -d --name berth-dev-user berth-dev-app-app` beside
      it, the dialog says the image stays because berth-dev-user uses it,
      and the app is still removed (remove berth-dev-user and the image
      afterwards).
- [ ] Copy `testdata/dockerfile` to `/tmp/berth-dev-moved`, Build & Run it
      as `berth-dev-moved`, then `mv /tmp/berth-dev-moved /tmp/gone`: Stop,
      Start and Remove… (with the image) still work. Delete `/tmp/gone`
      afterwards.
- [ ] `~/.config/berth/scenarios.json` has `"version": 3` with `scenarios`,
      `apps` and `opened` (no `projects`), each app's `envFilePath` a path or empty
      and no `envFile` key, and nothing was written into
      `testdata/dockerfile` (`git status`). A version 2 file whose app had
      `"envFile": true` reads as the `.env` next to its Dockerfile. Berth
      0.2.1 opened on that version 3 file says it is from a newer Berth,
      not that it is damaged.

## Tray

- [ ] The Berth icon shows in the GNOME top bar (Ubuntu's AppIndicators
      extension; `gnome-extensions list --enabled | grep -i appindicator`).
- [ ] Its tooltip counts containers: "Berth · N running · M stopped", and
      the counts change when a container stops or starts.
- [ ] The menu has the version, Check for updates…, Open Berth and Quit
      Berth; all work. A left click on the icon opens Berth (GNOME may open
      the menu instead: note which).
- [ ] With the window hidden to the tray, Check for updates… shows the
      window with the version popover open and checking; the answer shows
      in the popover.
- [ ] Closing the window hides Berth to the tray; it keeps running
      (`pgrep -x berth`).
- [ ] The first close in a run shows the notification "Berth is still
      running"; later closes in the same run do not, and neither does the
      first with Desktop notifications under the bell off.

## Notifications

Put another window in front of Berth for the desktop ones; each also adds
an entry under the bell. Remove the containers afterwards with
`docker rm -f note note2 note3`.

- [ ] `docker run -d --name note alpine sh -c 'exit 1'`: after about two
      seconds a desktop notification "note failed (exit code 1)". A click
      on it brings Berth to the front, on the container's Logs. On Wayland
      GNOME may only say "Berth is ready": note it.
- [ ] The same with Berth closed to the tray: the click shows the window.
- [ ] `docker start note`: a new entry, and a second notification that
      replaces the first one in GNOME's list.
- [ ] `docker run -d --name note3 --restart always alpine sh -c 'sleep 5;
      exit 1'`: one notification, and one entry that counts, "note3 failed 4
      times (exit code 1)". After `docker stop note3` and `docker start
      note3` its next failure is a new entry with a notification.
- [ ] `docker run -d --name note2 --health-cmd false --health-interval 2s
      --health-retries 1 alpine sleep 600`: "note2 is unhealthy", once.
- [ ] A container started with a small `--memory` that fills it: "… ran out
      of memory".
- [ ] Two services of a compose project that exit 1 together: one
      notification, "<project>: 2 containers failed", their names in it.
- [ ] A build or a scenario started in Berth, then another window in front:
      a notification when it is done and when it fails; a click opens its
      output. A cancelled one gives none, nor does a Stop or a Remove that
      worked.
- [ ] A second build of the same app replaces the notification of the first
      in GNOME's list, and its banner shows again.
- [ ] A notification clicked later from GNOME's list still leads to its
      entry; after `docker rm note` the entry says Removed instead.
- [ ] `docker stop` of a running container gives none, and with Berth in
      front there is a toast and no desktop notification.
- [ ] With Berth in the tray, `docker compose up -d` for a project in a
      terminal: no desktop notification. Berth opened again, the bell has a
      blue dot without a number, and the entry "<project>: 3 containers
      started" leads to its group. `stop`, `start`, `restart` and `down`
      each replace that entry; after `down` it says Removed.
- [ ] `docker compose up -d` again with everything running: no entry. Stop
      all, Start all, Restart all, Up all and Remove… in Berth: none of
      these entries either.
- [ ] `sudo systemctl restart docker` with a project running and Berth open:
      note whether the bell says that containers were stopped or started.
- [ ] The switch Desktop notifications under the bell is on at first. Off,
      nothing shows on the desktop and the entries still come; it stays off
      after Quit Berth and a new start. `~/.config/berth/notifications.json`
      has mode `600`.

## Minimise

- [ ] Minimise the window, then restore it from the dock: the screen comes
      back with current data.
- [ ] While minimised, check whether the streams stopped (see Performance).
      The GTK3 build may report no minimise; note the result.

## Folders, terminal, exports

- [ ] Open folder (project folder, bind mount, build folder) opens Files at
      that folder, not another app.
- [ ] Open in terminal: note which terminal opens (`x-terminal-emulator`,
      else `gnome-terminal`); the session is interactive and closes cleanly
      with `exit`.
- [ ] Without the `docker` CLI on the PATH, Open in terminal says so instead
      of opening an empty terminal (optional: test with a PATH without it).
- [ ] Export .log lands in the Downloads folder, also when the desktop
      language makes that folder localised (`xdg-user-dir DOWNLOAD`).

## Update notice

Needs a build with a version older than the newest release, for example
`wails3 task build VERSION=0.0.1`.

- [ ] About five seconds after start, the status bar shows
      `Update: <newest version>` next to `Berth 0.0.1` and a notice
      "Berth <version> is available" appears at the bottom left.
- [ ] How to update opens the site's install section in the default
      browser; Dismiss hides the notice, and after Quit Berth and a new
      start only the status bar chip shows.
- [ ] `~/.config/berth/update.json` exists with mode `600`, its folder
      `700` (`stat -c '%a %n' ~/.config/berth ~/.config/berth/update.json`).
- [ ] Every start asks GitHub: started again within the day, `lastCheck`
      in `update.json` moves to the new start.
- [ ] Click `Berth 0.0.1` in the status bar: the popover shows "Last
      checked: …" and Check for updates. Check for updates shows a spinner,
      then "Berth <version> is available" with How to update and Dismiss,
      also after that version was dismissed; `lastCheck` moves to now.
      Escape or a click outside closes the popover.
- [ ] A build of the newest version (`VERSION=<newest>`): Check for updates
      answers "Berth <newest> is the latest version".
- [ ] `BERTH_NO_UPDATE_CHECK=1 ~/.local/bin/berth`, with `update.json`
      removed first: no chip, no notice, and no `update.json` is written;
      the popover says checks are turned off by `BERTH_NO_UPDATE_CHECK`
      and Check for updates is disabled.
- [ ] Offline (Wi-Fi off), with `update.json` removed, Berth starts as
      usual and says nothing about updates; `update.json` has no
      `lastCheck` after it. Check for updates in the popover says "Could not
      reach GitHub. Try again later." Back online, the next start finds the
      update.
- [ ] Kept in the tray for more than a day (or with `lastCheck` in
      `update.json` edited to two days back), Open Berth makes the check
      again: `lastCheck` moves to now, and the toast does not come back
      for a version already shown in this session. Opened again within the
      day, it makes no request (`lastCheck` stays).

## Performance

- [ ] With the window hidden in the tray, `top -p "$(pgrep -x berth)"`
      shows Berth near 0 % CPU over a minute.
- [ ] Docker socket connections, counted on the daemon side:
      `sudo ss -xp | grep -c docker.sock`. Take the count with Berth quit
      (baseline), with Berth hidden in the tray (baseline + 1: the events
      stream only), and with Berth open on a container's Logs tab (more).
- [ ] After showing the window again, the streams come back (logs follow,
      stats update).
- [ ] Winter look (0.2.5): the logo wears a hat; a strip of ice lies under
      the tabs, and a sleigh, snow and a small tree with lights stand
      between them and the bell. The underline of the open tab is easy to
      see on the ice. At the start snow falls for about 10 s and piles up.
      It falls again after the window was hidden for more than 30 minutes,
      not after a short time, and after a click on the hat; ten showers in
      a row leave the snow low and uneven. The hat takes the click all over
      and a little around it; Containers next to it stays a tab.
- [ ] A click on the tree shakes its snow off. Dragging over the snow pushes
      it into a round hill up to about half the header, never cut off, and
      stops at the sleigh. Nothing covers the tabs, the bell or its panel.
- [ ] Two or three strokes that push the snow to one spot make a snowman; a
      click on it makes it fall apart, and another can be built.
- [ ] Dragging quickly to and fro over a wide part of the snow throws all of
      it up, and only a thin layer comes down; slow or one-way strokes
      never do.
- [ ] A click on the gift box beside the tree lifts its lid with a few
      sparks and opens a greeting. Esc, a click outside and Close all close
      it, and the lid goes down again.
- [ ] A scenario or an app started in Berth that comes up makes the lights
      on the tree twinkle for about 3 s; with another window focused they
      wait for the focus. Stop, Remove and failures do not.
- [ ] Its cost, as the CPU of `berth` and `WebKitWebProcess` in `top`, with
      the Images screen open and nothing else going on. At rest, or without
      the focus, it is the same as with Winter look off (click the version
      in the status bar). While something moves it is higher, and
      WebKitGTK may paint without a GPU: note the number during a shower.
- [ ] The Winter look choice survives Quit Berth and a start. With GNOME's
      Enable Animations off (Settings, Accessibility) no snow falls and
      nothing twinkles, and dragging still moves the snow.

## Open TODO(linux) items in the code

Line numbers may have moved since; search for `TODO(linux)` to find each
one. Tick each one and remove the TODO in the code once it is confirmed.

- [ ] `internal/desktop/desktop_linux.go:26`: `xdg-open` shows the folder in
      Files (Folders section above).
- [ ] `internal/desktop/desktop_linux.go:41`: which terminal
      `x-terminal-emulator` opens, and the `docker exec` session stays
      interactive in it.
- [ ] `internal/desktop/desktop_linux.go:59`: `xdg-user-dir DOWNLOAD`
      resolves a localised Downloads folder.
- [ ] `internal/desktop/desktop_linux.go`: a click in GNOME's notification
      list comes back with the ID (Notifications section above).
- [ ] `shell.go:40`: the tray icon shows in the GNOME top bar (AppIndicator
      extension) and a click opens Berth.
- [ ] `shell.go:65`: the GTK3 build reports no minimise or restore, so a
      minimised window may keep its streams: check with the socket count.
- [ ] `.claude/context/docker.md:34`: which image store `docker-ce` uses
      (`docker info`: Storage Driver, `driver-type`), and what the container
      root filesystem path looks like with it (`docker inspect --format
      '{{json .GraphDriver}}' <container>`).
- [ ] `frontend/src/lib/theme.css:80`: the thin dark scrollbars show in
      WebKitGTK (log pane, tables, the details page).
