#!/bin/sh
# Run on a disposable instance with no Telegram credentials or user files.
set -eu
cd "$(dirname "$0")"
tmp=$(mktemp -d)
instance=
cleanup_archive_test(){
  if [ -n "$instance" ]; then docker rm -f "$instance" >/dev/null; fi
  rm -rf "$tmp"
}
trap cleanup_archive_test EXIT
umask 077
mkdir "$tmp/keys" "$tmp/data" "$tmp/media"
openssl rand -hex 24 >"$tmp/keys/password"
export TEST_PASSWORD_FILE="$tmp/keys/password"
image=${TEST_IMAGE:-$(docker compose images -q archive | head -1)}
if [ -z "$image" ]; then echo 'Start the Compose service first.' >&2; exit 1; fi
start_test_archive(){
  instance=$(docker create -p 127.0.0.1::8080 "$image")
  if [ -f "$tmp/data/archive.sqlite" ]; then
    docker cp "$tmp/data" "$instance:/app/data"
    docker cp "$tmp/media" "$instance:/app/media"
  fi
  docker start "$instance" >/dev/null
}
start_test_archive
wait_for_archive(){
  for try in 1 2 3 4 5 6 7 8 9 10; do
    sleep 1
    address=$(docker port "$instance" 8080/tcp 2>/dev/null | head -1)
    if [ -n "$address" ] && curl -fs --max-time 4 "http://$address/" -o /dev/null; then
      export BASE_URL="http://$address"
      return 0
    fi
  done
  docker logs "$instance"
  return 1
}
wait_for_archive
(cd web && npx playwright test --workers=1)
docker exec "$instance" ffmpeg -loglevel error -nostdin -f lavfi -i color=c=blue:s=480x320:r=20:d=8 -c:v libx264 -pix_fmt yuv420p -movflags +faststart /app/media/example.mp4
docker stop "$instance" >/dev/null
docker cp "$instance:/app/data/." "$tmp/data/"
docker cp "$instance:/app/media/." "$tmp/media/"
docker rm "$instance" >/dev/null
instance=
python3 - "$tmp" <<'PY'
import os, hashlib, json, pathlib, sqlite3, sys
root = pathlib.Path(sys.argv[1])
clip = root / "media/example.mp4"
data = clip.read_bytes()
digest = hashlib.sha256(data).hexdigest()
target = root / "media/objects" / digest[:2] / digest
target.parent.mkdir(exist_ok=True)
clip.rename(target)
with sqlite3.connect(root / "data/archive.sqlite") as db:
    db.execute("PRAGMA trusted_schema=ON")
    db.execute("INSERT INTO chats(id,title,kind,archived) VALUES('u777','Zoe Morris','Private',1)")
    db.execute("INSERT INTO chats(id,title,kind,archived) VALUES('u42','Design Team','Group',1)")
    db.execute("INSERT INTO files(key,kind,size,hash) VALUES('d3','Videos',?,?)", (len(data),digest))
    db.execute("INSERT INTO refs VALUES('u42',1000,'d3')")
    db.execute("INSERT INTO chats(id,title,kind,archived) VALUES('c777','Weekend walks','Supergroup',1)")
    db.execute("INSERT INTO roster VALUES('c777','u777','Zoe Morris','zoe_example','Member',0,0,'userpic42')")
    voice = pathlib.Path("examples/lake.ogg").read_bytes()
    voice_hash = hashlib.sha256(voice).hexdigest()
    obj = root / "media/objects" / voice_hash[:2] / voice_hash
    obj.parent.mkdir(exist_ok=True)
    obj.write_bytes(voice)
    db.execute("INSERT INTO files(key,kind,size,hash) VALUES('d4','Voice',?,?)",(len(voice),voice_hash))
    db.execute("INSERT INTO refs VALUES('u42',997,'d4')")
    photo = pathlib.Path("examples/lake.jpg").read_bytes()
    photo_hash = hashlib.sha256(photo).hexdigest()
    avatar = root / "media/objects" / photo_hash[:2] / photo_hash
    avatar.parent.mkdir(exist_ok=True)
    avatar.write_bytes(photo)
    db.execute("INSERT INTO files(key,kind,size,hash) VALUES('userpic42','Avatars',?,?)", (len(photo),photo_hash))
    db.execute("INSERT INTO roster_state(chat,checked,pending) VALUES('u42',unixepoch(),0)")
    db.execute("INSERT INTO roster VALUES('u42','u42','Charlie','charlie_example','Owner',0,1,'userpic42')")
    db.execute("INSERT INTO roster VALUES('u42','u5555','Deleted account','','',1,1,'')")
    if os.environ.get("WEBK_FIXTURE"):
        db.execute("INSERT INTO chats(id,title,kind,archived) VALUES('g21','Planning group','Group',1)")
        for chat in ('g21','c777'):
            db.execute("INSERT INTO roster VALUES(?, 'u123','Alex Cooper','cooper','Admin',0,1,'')",(chat,))
            if chat=='g21':
                db.execute("INSERT INTO roster VALUES(?, 'u777','Zoe Morris','zoe','Owner',0,1,'')",(chat,))
            for mid in range(2001,2006):
                msg=dict(Chat=chat,ID=mid,Date=1764000000+mid,Text="Expedition checklist "+str(mid),Sender="u123",Author="Alex Cooper")
                db.execute("INSERT INTO messages(chat,id,date,text,body) VALUES(?,?,?,?,?)",(chat,mid,msg["Date"],msg["Text"],json.dumps(msg)))
        stickers = {}
        for mid, key, name, mime in [(996,"d5","star.webp","image/webp"),(994,"d6","star.webm","video/webm"),(993,"d7","orbit.tgs","application/x-tgsticker")]:
            sticker = (pathlib.Path("examples") / name).read_bytes()
            digest = hashlib.sha256(sticker).hexdigest()
            obj = root / "media/objects" / digest[:2] / digest
            obj.parent.mkdir(exist_ok=True)
            obj.write_bytes(sticker)
            db.execute("INSERT INTO files(key,kind,size,hash) VALUES(?,'Stickers',?,?)",(key,len(sticker),digest))
            db.execute("INSERT INTO refs VALUES('u42',?,?)",(mid,key))
            stickers[mid]=dict(Name=name,Key=key,Kind="Stickers",Mime=mime,Size=len(sticker))
    for i in range(1,1001):
        msg = dict(Chat="u42",ID=i,Date=1765000000+i*5000,Text=f"Message number {i}",Sender="u42",Author="Charlie",Out=i%3==0)
        if os.environ.get("WEBK_FIXTURE") and i in stickers:
            msg.update(Text="",Assets=[stickers[i]])
        if os.environ.get("WEBK_FIXTURE") and i==995:
            msg.update(Text="",Location=dict(Lat=46.50,Long=6.62,Title="Lake",Address="Lausanne"))
        if i==997:
            msg["Assets"]=[dict(Name="Voice.ogg",Key="d4",Kind="Voice",Mime="audio/ogg",Size=len(voice))]
        if i==999:
            msg.update(Out=False,Service="ChatJoinedByLink",Text="")
        if i==998:
            msg.update(Sender="u5555",Author="")
        if i==1000:
            msg["Assets"]=[dict(Name="Example.mp4",Key="d3",Kind="Videos",Mime="video/mp4",Size=len(data))]
        db.execute("INSERT INTO messages(chat,id,date,text,body) VALUES('u42',?,?,?,?)",(i,msg["Date"],msg["Text"],json.dumps(msg)))
db.execute("pragma wal_checkpoint(truncate)").fetchall()
db.close()
PY
test -s "$tmp/data/archive.sqlite"
start_test_archive
wait_for_archive
export FIXTURE=1 VIDEO=1
(cd web && npx playwright test --workers=1)
export AFTER_RESTART=1
docker restart "$instance" >/dev/null
wait_for_archive
(cd web && npx playwright test -g "Local video|after restart" --workers=1)
