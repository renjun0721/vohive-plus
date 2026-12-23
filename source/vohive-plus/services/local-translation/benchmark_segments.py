"""Inspect segmented recognition on the same synthetic telephone fixtures."""
import json,os,wave
from pathlib import Path
import numpy as np
from engine import Engine,resample
from benchmark import CASES
engine=Engine(os.environ.get('VOHIVE_TRANSLATION_MODELS','/data/models'))
rows=[]
for index,(source,original) in enumerate(CASES):
 with wave.open(f'/data/benchmarks/input-{index}-{source}.wav','rb') as f:
  samples=np.frombuffer(f.readframes(f.getnframes()),dtype='<i2').astype(np.float32)/32768
  samples=resample(samples,f.getframerate(),24000)
 samples=np.concatenate([samples,np.zeros(24000,dtype=np.float32)])
 stream=engine.new_stream();phrases=[]
 for at in range(0,len(samples),2400):
  text=engine.feed(stream,samples[at:at+2400])
  if text:phrases.append(text)
 target='zh' if source=='en' else 'en'
 row={'index':index,'original':original,'segmented_recognition':phrases,'translation':[engine.translate(text,target) for text in phrases]}
 rows.append(row);print(json.dumps(row,ensure_ascii=False),flush=True)
Path('/data/benchmarks/segmented-quality.json').write_text(json.dumps(rows,ensure_ascii=False,indent=2))
assert all(row['segmented_recognition'] for row in rows),'Missing phrase output'
