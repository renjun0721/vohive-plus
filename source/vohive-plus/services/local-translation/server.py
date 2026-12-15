"""Loopback-only adapter for VoHive's realtime translation wire protocol."""
import asyncio
import base64
from concurrent.futures import ThreadPoolExecutor
import ipaddress
import json
import os
import time
from aiohttp import WSMsgType, web
import numpy as np
from engine import Engine, MODEL_NAME
from captions import CaptionSession

class BacklogError(Exception): pass

def infer(function, *args):
 # Native libraries can include the utterance in error messages even with debug
 # disabled. Keep those messages out of container logs; return generic WS errors.
 saved = os.dup(2)
 try:
  with open(os.devnull,'wb') as sink:
   os.dup2(sink.fileno(),2)
   return function(*args)
 finally:
  os.dup2(saved,2)
  os.close(saved)

class Session:
 def __init__(self, ws, engine, executor, target):
  self.ws, self.engine, self.executor, self.target = ws, engine, executor, target
  self.frames, self.phrases, self.output = asyncio.Queue(60), asyncio.Queue(2), asyncio.Queue(2)
  self.input_samples, self.output_samples = 0, 0
  self.stream = engine.new_stream()
  self.send_lock = asyncio.Lock()

 async def send(self, value):
  async with self.send_lock: await self.ws.send_json(value)

 async def read(self):
  async for message in self.ws:
   if message.type != WSMsgType.TEXT: return
   event = json.loads(message.data)
   if event.get('type') == 'session.close': return
   if event.get('type') != 'session.input_audio_buffer.append': raise ValueError('Unsupported event')
   raw = base64.b64decode(event.get('audio', ''), validate=True)
   if not raw or len(raw)%2 or len(raw)>48000: raise ValueError('Invalid PCM frame')
   samples = np.frombuffer(raw,dtype='<i2').astype(np.float32)/32768.0
   if self.input_samples+len(samples)>24000*6: raise BacklogError()
   self.input_samples+=len(samples)
   self.frames.put_nowait(samples)

 async def decode(self):
  loop=asyncio.get_running_loop()
  while True:
   samples=await self.frames.get()
   text=await loop.run_in_executor(self.executor,infer,self.engine.feed,self.stream,samples)
   self.input_samples-=len(samples)
   if text: self.phrases.put_nowait(text)

 async def interpret(self):
  loop=asyncio.get_running_loop()
  while True:
   text=await self.phrases.get()
   result=await loop.run_in_executor(self.executor,infer,self.engine.interpret,text,self.target)
   if self.output_samples+len(result.audio)>24000*12: raise BacklogError()
   self.output_samples+=len(result.audio)
   self.output.put_nowait(result.audio)

 async def play(self):
  while True:
   samples=await self.output.get()
   due=time.monotonic()
   for at in range(0,len(samples),4800):
    chunk=samples[at:at+4800]
    await asyncio.sleep(max(0,due-time.monotonic()))
    raw=(np.clip(chunk,-1,1)*32767).astype('<i2').tobytes()
    await self.send({'type':'session.output_audio.delta','delta':base64.b64encode(raw).decode('ascii')})
    self.output_samples-=len(chunk)
    due=time.monotonic()+len(chunk)/24000
   # Preserve the final chunk's playback time before emitting the next phrase.
   await asyncio.sleep(max(0,due-time.monotonic()))

 async def run(self):
  tasks=[asyncio.create_task(f()) for f in (self.read,self.decode,self.interpret,self.play)]
  try:
   done,_=await asyncio.wait(tasks,timeout=3600,return_when=asyncio.FIRST_COMPLETED)
   for task in done:
    if task.exception(): raise task.exception()
   if not done: raise TimeoutError()
  except asyncio.CancelledError: raise
  except Exception:
   if not self.ws.closed:
    await self.send({'type':'error','error':{'code':'local_translation_unavailable'}})
  finally:
   for task in tasks: task.cancel()
   await asyncio.gather(*tasks,return_exceptions=True)
   await self.ws.close()

async def translate(request):
 # No forwarded-IP headers are trusted. Browsers must use VoHive's authenticated API.
 try: local=ipaddress.ip_address(request.remote or '').is_loopback
 except ValueError: local=False
 if not local or request.headers.get('Origin'): raise web.HTTPForbidden()
 if request.query.get('model') != MODEL_NAME: raise web.HTTPBadRequest(text='Unsupported local model')
 state=request.app['state']
 if state['sessions']>=2: raise web.HTTPServiceUnavailable(text='Local translation capacity reached')
 state['sessions']+=1
 ws=web.WebSocketResponse(max_msg_size=70000,heartbeat=20,receive_timeout=15)
 try:
  await ws.prepare(request)
  await ws.send_json({'type':'session.created'})
  async with asyncio.timeout(8):
   event=await ws.receive_json()
  target=event.get('session',{}).get('audio',{}).get('output',{}).get('language')
  if event.get('type')!='session.update' or target not in ('en','zh'): raise ValueError('Invalid session configuration')
  await ws.send_json({'type':'session.updated'})
  await Session(ws,request.app['engine'],request.app['executor'],target).run()
 except asyncio.CancelledError: raise
 except Exception:
  if ws.prepared and not ws.closed:
   await ws.send_json({'type':'error','error':{'code':'invalid_local_session'}})
 finally:
  state['sessions']-=1
  if ws.prepared: await ws.close()
 return ws

async def captions(request):
 try: local=ipaddress.ip_address(request.remote or '').is_loopback
 except ValueError: local=False
 if not local or request.headers.get('Origin'): raise web.HTTPForbidden()
 state=request.app['state']
 if state['sessions']>=2: raise web.HTTPServiceUnavailable(text='Local capacity reached')
 state['sessions']+=1
 ws=web.WebSocketResponse(max_msg_size=70000,heartbeat=20,receive_timeout=15)
 try:
  await ws.prepare(request)
  async with asyncio.timeout(8): event=await ws.receive_json()
  if event.get('type')!='session.start' or event.get('sample_rate')!=16000: raise ValueError('Invalid session')
  await ws.send_json({'type':'session.ready'})
  await CaptionSession(ws,request.app['engine'],request.app['executor'],infer).run()
 except asyncio.CancelledError: raise
 except Exception:
  if ws.prepared and not ws.closed: await ws.send_json({'type':'error','code':'local_captions_failed'})
 finally:
  state['sessions']-=1
  if ws.prepared: await ws.close()
 return ws

async def health(request):
 return web.json_response({'ready':True,'offline':True,'model':MODEL_NAME,'active_streams':request.app['state']['sessions'],'max_streams':2,'captions':True})

def create_app(engine):
 app=web.Application(client_max_size=70000)
 app['engine']=engine
 app['executor']=ThreadPoolExecutor(max_workers=1,thread_name_prefix='local-translation')
 app['state']={'sessions':0}
 app.router.add_get('/v1/realtime/translations',translate)
 app.router.add_get('/health',health)
 app.router.add_get('/v1/captions',captions)
 async def cleanup(app): app['executor'].shutdown(wait=True,cancel_futures=True)
 app.on_cleanup.append(cleanup)
 return app

if __name__=='__main__':
 engine=Engine(os.environ.get('VOHIVE_TRANSLATION_MODELS','/data/models'))
 web.run_app(create_app(engine),host='127.0.0.1',port=18778,access_log=None,print=None)
