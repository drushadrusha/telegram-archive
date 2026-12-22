#!/bin/sh
set -eu
cd "$(dirname "$0")"
rev=9d427e76a688569596e495ab43873bf05513c45e
if [ ! -d upstream ]; then
  git init upstream
  git -C upstream fetch --depth 1 https://github.com/TelegramOrg/Telegram-web-k.git "$rev"
  git -C upstream checkout --detach FETCH_HEAD
fi
cd upstream
test "$(git rev-parse HEAD)" = "$rev"
pnpm install --frozen-lockfile --ignore-scripts
cp ../map.ts src/archiveMap.ts
cp ../archive.ts src/archive.ts
cp ../start.ts src/localStart.ts
python3 - <<'PY'
from pathlib import Path
import re
html=Path("index.html")
html.write_text(re.sub(r"<script>.*?</script>", "", html.read_text(), flags=re.S))
def change(file, marker, replacement):
    path=Path(file)
    source=path.read_text()
    if replacement in source: return
    assert source.count(marker)==1, marker
    path.write_text(source.replace(marker,replacement))
change('src/lib/mtproto/transports/controller.ts','public async pingTransports() {','public async pingTransports() { return;')
change('src/components/connectionStatus.ts','const NO_STATUS = false;', 'const NO_STATUS = true;')
change('src/config/modes.ts',"noSharedWorker: isFlagOn('noSharedWorker')","noSharedWorker: true")
change('index.html',"img-src 'self' data: blob:;", "img-src 'self' data: blob: https://tile.openstreetmap.org;")
change('src/lib/mtproto/transports/controller.ts','public async waitForWebSocket() {','public async waitForWebSocket() { return;')
change('index.html','src/index.ts','src/localStart.ts')
file='src/lib/appManagers/apiManager.ts'
change(file,'import deferredPromise,', "import {archive} from '../../archive';\nimport deferredPromise,")
marker="CancellablePromise<MethodDeclMap[T]['res']> {"
change(file,marker,marker+"""
    const local = deferredPromise<any>();
    archive(method, params).then(value => local.resolve(value), error => local.reject(error));
    return local;
""")
marker="static async get(accountNumber: ActiveAccountNumber, updating?: boolean, fresh?: boolean) {"
change('src/lib/accounts/accountController.ts',marker,marker+"""
    if(accountNumber !== 1) return {} as AccountSessionData;
    const res = await fetch('/local/self');
    if(!res.ok) throw new Error('Archive disconnected');
    return {dcId: 2, userId: Number((await res.json()).id)} as AccountSessionData;
""")
geo=Path("src/components/wrappers/geo.ts")
source=geo.read_text()
if "archiveMap" not in source:
    start=source.index("    wrapPhoto({")
    end=source.index("  };\n\n  function getMetersPerPixel",start)
    source="import {drawMap} from '../../archiveMap';\n"+source[:start]+"""
    container.append(imageContainer);
    container.classList.remove('shimmer');
    svgPlaceholder.remove();
    oldImageContainer?.remove();
    middleware.onClean(drawMap(imageContainer,geo.lat,geo.long,zoom));
""" + source[end:]
    geo.write_text(source.replace("makeGoogleMapsUrl(geo)", "`https://www.openstreetmap.org/?mlat=${geo.lat}&mlon=${geo.long}`"))
PY
pnpm exec vite build
cp -R public/assets dist/
