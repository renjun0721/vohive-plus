"""Live original text and translations. No TTS, transcript files or logs."""
import asyncio
import base64
import json
import re
import numpy as np
from aiohttp import WSMsgType

class CaptionDecoder:
 def __init__(self,engine):
  self.engine=engine
  self.stream=engine.new_stream()
  self.ident=1
  self.last_partial_at=0
  self.previous=''

 def accept(self,samples):
  final=self.engine.feed16(self.stream,samples)
  if final:
   item=(str(self.ident),final,True)
   self.ident+=1
   self.previous=''
   self.last_partial_at=self.stream.total
   return item
  if self.stream.total-self.last_partial_at<16000 or not self.stream.vad.is_speech_detected(): return None
  self.last_partial_at=self.stream.total
  origin=self.stream.total-len(self.stream.history)
  begin=max(origin,self.stream.consumed_end,self.stream.total-16000*6)
  audio=self.stream.history[begin-origin:]
  if len(audio)<3200 or np.sqrt(np.mean(np.square(audio)))<.002: return None
  text=self.engine.recognize(audio,16000)
  if not text or text==self.previous: return None
  self.previous=text
  return str(self.ident),text,False

def target_language(text):
 han=len(re.findall(r'[\u4e00-\u9fff]',text))
 letters=len(re.findall(r'[A-Za-z]',text))
 return 'en' if han and han*2>=letters else 'zh'

class CaptionSession:
 def __init__(self,ws,engine,executor,infer):
  self.ws,self.engine,self.executor,self.infer=ws,engine,executor,infer
  self.frames=asyncio.Queue(60)
  self.pending=0
  self.decoder=CaptionDecoder(engine)

 async def read(self):
  async for message in self.ws:
   if message.type!=WSMsgType.TEXT: return
   event=json.loads(message.data)
   if event.get('type')!='audio': raise ValueError('Invalid audio event')
   raw=base64.b64decode(event.get('audio',''),validate=True)
   if not raw or len(raw)%2 or len(raw)>32000: raise ValueError('Invalid PCM')
   samples=np.frombuffer(raw,dtype='<i2').astype(np.float32)/32768
   if self.pending+len(samples)>16000*6: raise ValueError('Backlog')
   self.pending+=len(samples)
   self.frames.put_nowait(samples)

 async def decode(self):
  loop=asyncio.get_running_loop()
  while True:
   samples=await self.frames.get()
   item=await loop.run_in_executor(self.executor,self.infer,self.decoder.accept,samples)
   self.pending-=len(samples)
   if not item: continue
   ident,text,final=item
   event={'type':'caption','id':ident,'text':text,'translation':'','final':final}
   await self.ws.send_json(event)
   try:
    translated=await loop.run_in_executor(self.executor,self.infer,self.engine.translate,text,target_language(text))
    event['translation']=translated
    await self.ws.send_json(event)
   except asyncio.CancelledError: raise
   except Exception:
    # Original remains available; do not expose model errors containing speech.
    event['error']='本机文字翻译失败，识别原文已保留'
    await self.ws.send_json(event)

 async def run(self):
  tasks=[asyncio.create_task(f()) for f in (self.read,self.decode)]
  try:
   done,_=await asyncio.wait(tasks,timeout=3600,return_when=asyncio.FIRST_COMPLETED)
   for task in done:
    if task.exception(): raise task.exception()
   if not done: raise TimeoutError()
  finally:
   for task in tasks: task.cancel()
   await asyncio.gather(*tasks,return_exceptions=True)
