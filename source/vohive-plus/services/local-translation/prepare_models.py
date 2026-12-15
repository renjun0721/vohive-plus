"""Download only public model assets; never load application credentials."""
import concurrent.futures, hashlib, json, os, pathlib, shutil, tarfile, urllib.request, zipfile
ROOT = pathlib.Path(os.environ.get('VOHIVE_TRANSLATION_MODELS', '/data/models'))
ASSETS = [
 ('sensevoice-int8.tar.bz2', 'https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2024-07-17.tar.bz2'),
 ('silero_vad.onnx', 'https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/silero_vad.onnx'),
 ('tts-en.tar.bz2', 'https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/matcha-icefall-en_US-ljspeech.tar.bz2'),
 ('tts-zh.tar.bz2', 'https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/matcha-icefall-zh-baker.tar.bz2'),
 ('vocos-22khz-univ.onnx', 'https://github.com/k2-fsa/sherpa-onnx/releases/download/vocoder-models/vocos-22khz-univ.onnx'),
 ('mt-en-zh.zip', 'https://object.pouta.csc.fi/Tatoeba-MT-models/eng-zho/opus-2020-07-17.zip'),
 ('mt-zh-en.zip', 'https://object.pouta.csc.fi/Tatoeba-MT-models/zho-eng/opus-2020-07-17.zip'),
]

def fetch(asset):
 name, url = asset
 target = ROOT / 'downloads' / name
 if not target.exists():
  temp = target.with_suffix(target.suffix+'.part')
  request = urllib.request.Request(url, headers={'User-Agent':'VoHive-Local-Translation/0.1.38'})
  with urllib.request.urlopen(request, timeout=60) as r, temp.open('wb') as f:
   shutil.copyfileobj(r, f, length=1<<20)
  temp.replace(target)
 digest = hashlib.sha256(target.read_bytes()).hexdigest()
 print(json.dumps({'asset':name,'size':target.stat().st_size,'sha256':digest}), flush=True)
 return {'file':name,'url':url,'size':target.stat().st_size,'sha256':digest}

def extract(source, destination):
 destination.mkdir(parents=True, exist_ok=True)
 def safe(name):
  p = pathlib.PurePosixPath(name)
  if p.is_absolute() or '..' in p.parts: raise ValueError('Unsafe archive path')
  return destination / p
 if source.suffix=='.zip':
  with zipfile.ZipFile(source) as archive:
   for member in archive.infolist():
    out=safe(member.filename)
    if member.is_dir():out.mkdir(parents=True,exist_ok=True);continue
    out.parent.mkdir(parents=True,exist_ok=True)
    with archive.open(member) as src, out.open('wb') as dst:shutil.copyfileobj(src,dst)
 else:
  with tarfile.open(source) as archive:
   for member in archive:
    out=safe(member.name)
    if member.isdir():out.mkdir(parents=True,exist_ok=True);continue
    if not member.isfile():continue
    out.parent.mkdir(parents=True,exist_ok=True)
    with archive.extractfile(member) as src, out.open('wb') as dst:shutil.copyfileobj(src,dst)

if __name__=='__main__':
 (ROOT/'downloads').mkdir(parents=True,exist_ok=True)
 with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool: manifest=list(pool.map(fetch,ASSETS))
 locked=pathlib.Path(__file__).with_name('models.lock.json')
 if locked.exists():
  expected={x['file']:x['sha256'] for x in json.loads(locked.read_text())}
  assert all(expected.get(x['file'])==x['sha256'] for x in manifest),'Model checksum mismatch'
 (ROOT/'downloads-manifest.json').write_text(json.dumps(manifest,indent=2))
 for name, _ in ASSETS:
  if name.endswith('.onnx'):
   shutil.copy2(ROOT/'downloads'/name,ROOT/name)
  else:
   out=ROOT/(name.split('.')[0] if name.startswith('mt-') else 'speech')
   marker=ROOT/(name+'.extracted')
   if not marker.exists():extract(ROOT/'downloads'/name,out);marker.touch()
 print('Model download and extraction complete',flush=True)
