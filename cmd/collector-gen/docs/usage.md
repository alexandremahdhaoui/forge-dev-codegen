# collector-gen

`collector-gen` writes the settings of the OpenTelemetry collector, so that the
collector never loses an event that it confirmed. The collector is a program that
receives events, metrics and traces from your servers. The collector keeps every event
in files and sends the data to the stores that you name. A store is a database such as
GreptimeDB.

**The directory of the collector grows with every event, and nothing deletes the event
files today.** Look at its size from time to time and move old files away before the
disk is full:

```sh
du -sh /var/lib/observability/events /var/lib/observability/queue
```

One event needs about 550 bytes in the files, so one million events in a day need about
550 MB. Every file except `events.jsonl` is complete, and you may move it to another
place.

## Example

The settings are a cell with its own `forge-dev.yaml`:

```yaml
name: collector
kind: collector
version: 0.1.0
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/collector-gen
layout:
  addr: 0.0.0.0:4318
  directory: /var/lib/observability
  exporters:
    - name: fast-store
      url: http://fast-store.observability:4000/v1/otlp
      headers:
        X-Greptime-DB-Name: public
      signals:
        - events
        - metrics
        - traces
```

| Key | Meaning |
|---|---|
| `addr` | the address on which the collector listens. Your servers get this address as the setting `observability-collector-url`, for example `http://collector:4318` |
| `directory` | the place of the event files and the queues. The path is complete and starts with `/` |
| `exporters` | the stores that get data. The files get every event without an entry |
| `name` | the name of the store. The queue on the disk carries the name, so a new name starts with an empty queue |
| `url` | the address of the store. The collector adds `/v1/logs`, `/v1/metrics` or `/v1/traces` |
| `headers` | fixed headers of each call. The key can be left out |
| `signals` | which of `events`, `metrics` and `traces` the store gets |

A store that needs one database for each signal gets one entry for each signal, with its
own `headers`.

## Files

| File | Holds |
|---|---|
| `zz_generated.collector.yaml` | the settings of the collector |
| `zz_generated.refill.yaml` | the settings that send saved events to the stores again. The file exists only when a store takes events |

The settings need the program `otelcol-contrib`. The tests of `collector-gen` run with
version 0.167.0. The smaller program `otelcol` has no queue on the disk and does not
start with these settings.

```sh
otelcol-contrib --config=zz_generated.collector.yaml
```

The generated file is the list of all numbers. Write a number of your own into a second
file, and name this file after the first one:

```sh
otelcol-contrib --config=zz_generated.collector.yaml --config=own-numbers.yaml
```

## What keeps the events

| Setting | What happens without it |
|---|---|
| `rotation` of the files | the collector empties its file at each start |
| `max_backups: 0` | the collector keeps only 100 old files and deletes the others without a log line |
| `storage` and `fsync` of the queue | the queue lives in memory, and its events are gone when the collector dies |
| `queue_size` of the events | the queue holds 1000 calls. When a store is down for longer, the collector answers 503, although the files hold the events |
| `max_elapsed_time: 0s` | the collector drops the events of a store that is down for more than 5 minutes |
| no processor `batch` | the processor `batch` confirms events that it holds only in memory |

## When a store is down

The servers notice nothing. The collector confirms each event as soon as the files and
the queue hold it. The queue sends the events when the store is back.

Only the disk limits the queue for the events. During the failure, one event needs about
550 bytes in the queue and 550 bytes in the files. One million events in a day therefore
need about 1.1 GB for each day of the failure. A second store with events that is down
too has its own queue.

Metrics and traces have their own queues of 1000 calls, so they never fill the disk of
the events. When such a queue is full, the collector answers 503, and the server writes
the lost data into its log.

## When the disk is full

The collector answers 503 to each event. The events stay in the table `outbox` of each
server, and the server sends them again when the disk has room. Move old event files
away to make room.

The files keep every confirmed event, but one line needs a repair. The last refused call
leaves half a line, and the first call after the failure stands behind it in the same
line. No program can read this joined line. A power cut can leave half a line in the same
way. These commands look into all event files, and the new file `repaired.jsonl` gets
only the calls of the joined lines, each call on its own line:

```sh
umask 077
grep -ah '.{"resourceLogs":' /var/lib/observability/events/*.jsonl | sed 's/\(.\){"resourceLogs":/\1\n{"resourceLogs":/g' > repaired.jsonl
```

Run the commands outside of the directory `events`. Never change a file in `events`,
because the collector writes into the newest one. The half call stays in `repaired.jsonl`
as a line that no program can read. The server sends the events of the half call again,
so they stand in a later line of the event files.

## When the queue stays large

The file of a queue never gets smaller by itself. A large file in the directory `queue`
therefore does not mean that events wait. The file has its old size after the store
received everything, and the collector uses the free room in the file again.

Stop the collector and start it once with two more settings to make the files small. The
events that still wait stay in the queue:

```sh
otelcol-contrib --config=zz_generated.collector.yaml \
  --set=extensions.file_storage.compaction.on_start=true \
  --set=extensions.file_storage.compaction.directory=/var/lib/observability/queue
```

The collector writes each file a second time before it deletes the old one, so the disk
needs room for the waiting events.

## Who can read the events

The collector creates the directories `events` and `queue` with the mode 0700. Only the
user of the collector and `root` can read the events, so run the commands of this guide
as one of these two users. The collector does not change a directory that already exists.
Correct such a directory once:

```sh
chmod 700 /var/lib/observability/events /var/lib/observability/queue
```

## Send saved events again

A store can refuse a call for ever, for example with the status 400. The collector then
drops the call for this store and writes a line with `Exporting failed. Dropping data.`,
the name of the store and the number of events. The files still hold these events.

Send the events of the files again. The collector can run at the same time:

```sh
EVENT_FILES='/var/lib/observability/events/*.jsonl' otelcol-contrib --config=zz_generated.refill.yaml
```

`EVENT_FILES` is one path, and the path may hold `*`. The program prints a line with `Logs`
for each part that it read, also when the store refuses the part. A refused part has the
line `Exporting failed` too. The program does not end by itself. End the program with
Ctrl+C when no new line appears for a minute.

The program skips a joined line. Was the disk full or the power gone since the last time?
Then run the commands of the part "When the disk is full" and send the new file too:

```sh
EVENT_FILES=repaired.jsonl otelcol-contrib --config=zz_generated.refill.yaml
```

The store gets some events a second time. An event always has the same `log.record.uid`,
so a query can count each event once.

## Refused settings

The engine refuses each mistake on its line:

- an unknown key and a missing key
- an `addr` without a port, a `directory` that is no complete path, and a `url` without
  `http://` or `https://`
- a `url` with `/v1/logs`, `/v1/metrics` or `/v1/traces` at its end
- two stores with one name
- metrics or traces that no store takes, because the collector would answer 404
- the headers `Authorization`, `Cookie`, `Proxy-Authorization`, `Api-Key` and
  `X-Api-Key`, a user or a password in a `url`, and a `$` in a text, because git holds
  no secret

`collector-gen` cannot reach a store that needs a password yet.
