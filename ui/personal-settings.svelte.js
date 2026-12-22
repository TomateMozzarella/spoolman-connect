export function createPersonalSettings(host) {
  let fallback=$state(false);
  let values=$state({});
  let failure=$state(undefined);
  const committed=new Map();
  const writes=new Map();
  function request(method,body) {
    return host.client.transport.call({
      id:method==='GET'?'get-spoolman-personal-settings':'save-spoolman-personal-setting',
      method,path:`/api/v1/modules/${host.namespace}/personal-settings`,response:'json',
      anonymous:false,...(body?{body:'application/json'}:{})
    },body?{body}:{},host.signal);
  }
  const ready=host.store.ready().then(async()=>{
    if(host.signal.aborted)return;
    const err=host.store.error;
    if(err?.code!=='core.resource/STATE_NOT_CONFIGURED')return;
    fallback=true;
    try {
      const loaded=await request('GET');
      if(host.signal.aborted)return;
      values=loaded;
      for(const [key,value] of Object.entries(loaded))committed.set(key,value);
    } catch(error) {failure=error;}
  });
  async function set(key,value) {
    await ready;
    if(host.signal.aborted)return;
    if(!fallback){host.store.set(key,value);return;}
    values[key]=value;
    const previous=writes.get(key)??Promise.resolve();
    const next=previous.then(async()=>{
      try{
        await request('PUT',{key,value});
        committed.set(key,value);
        failure=undefined;
      }catch(error){
        failure=error;
        if(values[key]===value){
          if(committed.has(key))values[key]=committed.get(key);
          else delete values[key];
        }
      }
    });
    writes.set(key,next);
    await next;
    if(writes.get(key)===next)writes.delete(key);
  }
  return {
    get(key){return fallback?values[key]:host.store.get(key)},
    set,
    get error(){return fallback?failure:host.store.error}
  };
}
