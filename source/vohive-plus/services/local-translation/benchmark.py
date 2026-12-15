"""Synthetic speech and fixed public sentences only. Run with --network none."""
import audioop
import json
import os
from pathlib import Path
import resource
import time
import wave
import numpy as np
from engine import Engine,resample,ASR_DIR

CASES=[
 ('en','Hello, can you hear me clearly?'),
 ('en','Please call me tomorrow morning.'),
 ('en','I do not want to cancel my appointment.'),
 ('en','The total is twenty five pounds.'),
 ('zh','你好，请问你能听到我说话吗？'),
 ('zh','请明天上午给我打电话。'),
 ('zh','我不想取消预约。'),
 ('zh','一共是二十五英镑。'),
]
def write_wave(path,samples,rate):
 with wave.open(str(path),'wb') as f:
  f.setnchannels(1);f.setsampwidth(2);f.setframerate(rate)
  f.writeframes((np.clip(samples,-1,1)*32767).astype('<i2').tobytes())

def phone_audio(samples):
 samples=resample(samples,24000,8000)
 raw=(np.clip(samples,-1,1)*32767).astype('<i2').tobytes()
 raw=audioop.ulaw2lin(audioop.lin2ulaw(raw,2),2)
 return np.frombuffer(raw,dtype='<i2').astype(np.float32)/32768.0

if __name__=='__main__':
 out=Path('/data/benchmarks');out.mkdir(exist_ok=True)
 started=time.monotonic();engine=Engine(os.environ.get('VOHIVE_TRANSLATION_MODELS','/data/models'))
 report={'asr_model':ASR_DIR,'load_seconds':time.monotonic()-started,'synthetic_only':True,'network':'none','cases':[]}
 print(json.dumps({'load_seconds':report['load_seconds']}),flush=True)
 for i,(source,text) in enumerate(CASES):
  target='zh' if source=='en' else 'en'
  t=time.monotonic();direct=engine.interpret(text,target)
  original=engine.synthesize(text,source);phone=phone_audio(original)
  write_wave(out/f'input-{i}-{source}.wav',phone,8000)
  begin=time.monotonic();recognized=engine.recognize(phone,8000);asr=time.monotonic()-begin
  fullband=engine.recognize(original,24000)
  translated=engine.interpret(recognized,target) if recognized else None
  if translated: write_wave(out/f'output-{i}-{target}.wav',translated.audio,24000)
  row={'source':source,'original':text,'direct_translation':direct.translated,'recognized':recognized,
       'recognized_fullband':fullband,'status':'ok' if translated else 'empty_asr','translation':translated.translated if translated else '','input_seconds':len(phone)/8000,'asr_seconds':asr,
       'asr_rtf':asr/(len(phone)/8000),'mt_seconds':translated.mt_seconds if translated else None,'tts_seconds':translated.tts_seconds if translated else None,
       'tts_rtf':translated.tts_seconds/(len(translated.audio)/24000) if translated else None,'output_seconds':len(translated.audio)/24000 if translated else 0}
  report['cases'].append(row);print(json.dumps(row,ensure_ascii=False),flush=True)
 report['peak_rss_mib']=resource.getrusage(resource.RUSAGE_SELF).ru_maxrss/1024
 (out/'benchmark.json').write_text(json.dumps(report,ensure_ascii=False,indent=2))
 print(json.dumps({'peak_rss_mib':report['peak_rss_mib'],'completed_cases':len(report['cases'])}),flush=True)
