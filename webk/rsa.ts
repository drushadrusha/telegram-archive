export function parseRSAPublicKeyPEM(pem: string): { modulus: string; exponent: string } {
  const b64 = pem.replace(/-----[^-]+-----/g, "").replace(/\s+/g, "");
  const raw = atob(b64);
  const der = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) der[i] = raw.charCodeAt(i);

  let pos = 0;
  function readLen(): number {
    let b = der[pos++];
    if (b < 0x80) return b;
    const count = b & 0x7f;
    let len = 0;
    for (let i = 0; i < count; i++) len = (len << 8) | der[pos++];
    return len;
  }
  function readIntHex(): string {
    if (der[pos++] !== 0x02) throw new Error("Invalid RSA key INTEGER tag");
    let len = readLen();
    let start = pos;
    pos += len;
    while (len > 1 && der[start] === 0x00) {
      start++;
      len--;
    }
    let hex = "";
    for (let i = start; i < start + len; i++) {
      hex += der[i].toString(16).padStart(2, "0");
    }
    return hex;
  }

  if (der[pos++] !== 0x30) throw new Error("Invalid RSA key SEQUENCE tag");
  readLen();
  const modulus = readIntHex();
  const exponent = readIntHex();
  return { modulus, exponent };
}

export function decodeBase64(b64: string): Uint8Array {
  const raw = atob(b64);
  const out = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}
