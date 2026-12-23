"""Exercise the real local model service with synthetic telephone-rate fixtures."""
import asyncio,base64,json,time,wave
from pathlib import Path
import aiohttp,numpy as np
from engine import resample,MODEL_NAME

async def run_case(index,source):
 path=Path('/data/benchmarks')/f'input-{index}-{source}.wav'
 with wave.open(str(path),'rb') as f:
  samples=np.frombuffer(f.readframes(f.getnframes()),dtype='<i2').astype(np.float32)/32768
  samples=resample(samples,f.getframerate(),24000)
 target='zh' if source=='en' else 'en'
 async with aiohttp.ClientSession() as client:
  async with client.ws_connect('http://127.0.0.1:18778/v1/realtime/translations?model='+MODEL_NAME) as ws:
   assert (await ws.receive_json())['type']=='session.created'
   await ws.send_json({'type':'session.update','session':{'audio':{'output':{'language':target}}}})
   assert (await ws.receive_json())['type']=='session.updated'
   begin=time.monotonic();expected_end=begin+len(samples)/24000;first=None;output=[]
   async def send():
    audio=np.concatenate([samples,np.zeros(24000*3,dtype=np.float32)])
    for at in range(0,len(audio),2400):
     await asyncio.sleep(max(0,begin+at/24000-time.monotonic()))
     raw=(np.clip(audio[at:at+2400],-1,1)*32767).astype('<i2').tobytes()
     await ws.send_json({'type':'session.input_audio_buffer.append','audio':base64.b64encode(raw).decode()})
   sender=asyncio.create_task(send())
   try:
    async with asyncio.timeout(len(samples)/24000+12):
     while True:
      try: event=await ws.receive_json(timeout=.7 if output and sender.done() else 6)
      except asyncio.TimeoutError:
       if output and sender.done():break
       raise
      if event.get('type')=='error':raise RuntimeError('Local translation failed')
      if event.get('type')!='session.output_audio.delta':continue
      pcm=base64.b64decode(event['delta'],validate=True);assert len(pcm)%2==0
      if first is None:first=time.monotonic()
      output.append(pcm)
   finally:
    sender.cancel();await asyncio.gather(sender,return_exceptions=True)
   raw=b''.join(output)
   assert len(raw)>4800 and np.max(np.abs(np.frombuffer(raw,dtype='<i2').astype(np.int32)))>100,'No translated speech'
   with wave.open(str(Path('/data/benchmarks')/f'stream-output-{index}-{target}.wav'),'wb') as f:
    f.setnchannels(1);f.setsampwidth(2);f.setframerate(24000);f.writeframes(raw)
   return {'index':index,'source':source,'target':target,'first_audio_after_input_end_seconds':first-expected_end,'output_seconds':len(raw)/48000}

async def main():
 rows=[]
 for i in range(8):
  row=await run_case(i,'en' if i<4 else 'zh');rows.append(row);print(json.dumps(row),flush=True)
 duplex=await asyncio.gather(run_case(0,'en'),run_case(6,'zh'))
 result={'passed':True,'synthetic_only':True,'sequential':rows,'duplex':duplex}
 Path('/data/benchmarks/stream-benchmark.json').write_text(json.dumps(result,indent=2))
 print('PASS: real offline models produced paced speech in both directions, including simultaneous streams',flush=True)
if __name__=='__main__':asyncio.run(main())
