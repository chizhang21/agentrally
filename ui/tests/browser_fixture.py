"""Native Definition/Instance API fixture. Never contacts Kubernetes."""
import hashlib,json
from http.server import BaseHTTPRequestHandler
from pathlib import Path
from urllib.parse import urlparse
ROOT=Path(__file__).resolve().parents[1]
CLUSTERS=[{'id':'east','name':'East cluster','connectionState':'Online'},{'id':'west','name':'West cluster','connectionState':'Unavailable','reason':'Cluster API or ClusterCapabilities is unavailable'}]
def resource(kind,name,spec,namespace=None):
    obj={'apiVersion':'arally.io/v1alpha1','kind':kind,'metadata':{'name':name,'uid':kind+'-'+name,'resourceVersion':'1','generation':1},'spec':spec,'status':{}}
    if namespace:obj['metadata']['namespace']=namespace
    observe(obj)
    return obj
def observe(item,restart=False):
    kind=item['kind'];status=item['status'];spec=item['spec'];generation=item['metadata']['generation']
    status['conditions']=[{'type':'Ready','status':'True','observedGeneration':generation,'reason':'ResourcesPrepared'}]
    if kind=='AgentDefinition':status['currentRevision']=hashlib.sha256(json.dumps(spec,sort_keys=True).encode()).hexdigest()
    if kind!='AgentInstance':return
    definition=definitions.get(spec['agentGroupRef']['name']+'/'+spec['definitionRef']['name'])
    if definition and (not status.get('definition') or (restart and spec.get('revision'))):status['definition']={'name':definition['metadata']['name'],'uid':definition['metadata']['uid'],'revision':spec.get('revision') or definition['status']['currentRevision']}
    if spec.get('operatingMode')=='Suspended':
        status['conditions']=[{'type':'Ready','status':'False','observedGeneration':generation,'reason':'Suspended'},{'type':'Suspended','status':'True','observedGeneration':generation}]
        return
    status['sandboxName']=item['metadata']['name']+'-sandbox';status['podUID']=str(generation)
    workspace=spec.get('workspace') or (definition or {}).get('spec',{}).get('workspace')
    if workspace:
        claim=workspace.get('existingClaimRef',{}).get('name') or item['metadata']['name']+'-private-pvc'
        status['volumeClaims']={'agentrally-workspace':claim}
        if workspace.get('existingClaimRef') or workspace.get('persistence'):status['workspace']={'claimName':claim,'uid':'pvc-retained-uid'}
    status['conditions'] += [{'type':'Available','status':'True','observedGeneration':generation},{'type':'ConfigurationApplied','status':'True','observedGeneration':generation}]
groups={'demo':resource('AgentGroup','demo',{})};groups['demo']['status']['namespace']='agentrally-demo'
definitions={}
definitions['demo/worker']=resource('AgentDefinition','worker',{'agentGroupRef':{'name':'demo'},'template':'generic','container':{'image':'example/agent:v1'}},'agentrally-demo')
instances={'demo/agent':resource('AgentInstance','agent',{'agentGroupRef':{'name':'demo'},'definitionRef':{'name':'worker'},'operatingMode':'Running'},'agentrally-demo')}
secrets={'provider':{'name':'provider','keys':['api-key'],'resourceVersion':'1'}}
pvcs={'retained':{'name':'retained','spec':{'storageClassName':'block','accessModes':['ReadWriteOnce'],'resources':{'requests':{'storage':'20Gi'}}},'status':{'phase':'Bound','capacity':{'storage':'20Gi'}}}}
capabilities=[{'metadata':{'name':'cluster','generation':1},'status':{'runtimes':[{'name':'kata','family':'kata','status':'Observed','eligibleNodes':2}],'storageClasses':[{'name':'block','provisioner':'csi.example','type':'Block','status':'Observed'}],'networkPolicy':{'status':'Supported','enforcementVerified':False},'conditions':[
{'type':'DiscoveryReady','status':'True','observedGeneration':1,'lastTransitionTime':'2026-10-20T01:00:00Z','reason':'ResourcesObserved','message':'Configuration observed'},
{'type':'RuntimeDiscoveryReady','status':'True','observedGeneration':0,'lastTransitionTime':'2026-10-21T01:00:00Z','reason':'ResourcesObserved','message':'Previous configuration observed'},
{'type':'StorageDiscoveryReady','status':'False','observedGeneration':1,'lastTransitionTime':'2026-10-22T01:00:00Z','reason':'PermissionDenied','message':'Storage discovery denied'}]}}]
writes=[]
class Handler(BaseHTTPRequestHandler):
    def log_message(self,*args):pass
    def send(self,body,status=200,mime='application/json'):
        raw=body.encode() if isinstance(body,str) else json.dumps(body).encode();self.send_response(status);self.send_header('Content-Type',mime);self.send_header('Content-Length',str(len(raw)));self.end_headers();self.wfile.write(raw)
    def do_GET(self):
        path=urlparse(self.path).path
        if path=='/v1/auth/config':return self.send({'registrationEnabled':True})
        if path=='/v1/platform/config':return self.send({'toolGateway':{'enabled':True,'publicURL':'https://tools.example'},'e2b':{'enabled':False}})
        if path=='/v1/auth/me':return self.send({'user':{'id':'fixture-admin','username':'fixture-admin','platformAdmin':True},'csrfToken':'fixture-csrf'})
        if path=='/v1/clusters':return self.send({'items':CLUSTERS})
        if path=='/v1/clusters/west/agent-groups':return self.send({'error':{'message':'Cluster unavailable'}},503)
        if path.endswith('/capabilities'):return self.send({'items':capabilities})
        if path=='/v1/users':return self.send({'items':[{'username':'fixture-admin','platformAdmin':True}]})
        parts=path.split('/')
        if len(parts)>=5 and parts[1:5]==['v1','clusters','east','agent-groups']:
            if len(parts)==5:return self.send({'items':[{'resource':x,'role':'Owner'} for x in groups.values()]})
            group=groups.get(parts[5])
            if not group:return self.send({'error':{'message':'Resource not found'}},404)
            if len(parts)==6:return self.send({'resource':group,'role':'Owner'})
            if parts[6] in ['definitions','instances']:
                items=definitions if parts[6]=='definitions' else instances
                if len(parts)==7:return self.send({'items':[{'resource':x} for x in items.values() if x['spec']['agentGroupRef']['name']==parts[5]]})
                item=items.get(parts[5]+'/'+parts[7]);return self.send({'resource':item}) if item else self.send({'error':{'message':'Resource not found'}},404)
            if parts[6]=='secrets':return self.send({'items':list(secrets.values())})
            if parts[6]=='pvcs':return self.send({'items':list(pvcs.values())})
            if parts[6]=='members':return self.send({'items':[{'user':{'username':'fixture-admin'},'role':'Owner'}]})
        if path.startswith('/v1/'):return self.send({'error':{'message':'Not found'}},404)
        asset=ROOT/'static'/path.lstrip('/')
        if asset.is_file():return self.send(asset.read_text(),mime='text/javascript' if asset.suffix=='.js' else 'text/css')
        return self.send((ROOT/'static/index.html').read_text(),mime='text/html')
    def mutation(self):
        path=urlparse(self.path).path;body=json.loads(self.rfile.read(int(self.headers.get('Content-Length',0))) or b'{}')
        writes.append({'method':self.command,'path':path,'body':body,'match':self.headers.get('If-Match')})
        if path.startswith('/v1/auth/'):return self.send({'user':{'username':'fixture-admin','platformAdmin':True},'csrfToken':'fixture-csrf'})
        parts=path.split('/')
        if len(parts)<5:return self.send({})
        if parts[4]=='agent-groups' and len(parts)==5:
            item=resource('AgentGroup',body['name'],body['spec']);item['status']['namespace']=body['spec'].get('namespace','agentrally-'+body['name']);groups[body['name']]=item;return self.send({'resource':item,'role':'Owner'},201)
        if len(parts)==6 and self.command=='PUT':
            item=groups[parts[5]]
            if body['resourceVersion']!=item['metadata']['resourceVersion']:return self.send({'error':{'message':'Resource changed'}},409)
            item['spec']=body['spec'];item['metadata']['generation']+=1;item['metadata']['resourceVersion']=str(int(item['metadata']['resourceVersion'])+1);observe(item);return self.send({'resource':item,'role':'Owner'})
        if len(parts)==7 and parts[6]=='secrets':
            item={'name':body['name'],'keys':sorted(body['data']),'resourceVersion':'1'};secrets[body['name']]=item;return self.send(item,201)
        if len(parts)>6 and parts[6] in ['definitions','instances']:
            is_definition=parts[6]=='definitions';items=definitions if is_definition else instances;kind='AgentDefinition' if is_definition else 'AgentInstance'
            if len(parts)==7:
                spec=body['spec'];allowed=json.loads((ROOT.parent/'api/schemas'/('agentdefinitions.json' if is_definition else 'agentinstances.json')).read_text())['properties']['spec']['properties']
                if not set(spec)<=set(allowed):return self.send({'error':{'message':'Unsupported native spec'}},422)
                if not is_definition and parts[5]+'/'+spec['definitionRef']['name'] not in definitions:return self.send({'error':{'message':'Definition missing'}},422)
                item=resource(kind,body['name'],spec,groups[parts[5]]['status']['namespace']);items[parts[5]+'/'+body['name']]=item;return self.send({'resource':item},201)
            key=parts[5]+'/'+parts[7];item=items[key]
            if self.command=='DELETE':
                if self.headers.get('If-Match')!='"'+item['metadata']['resourceVersion']+'"':return self.send({'error':{'message':'Resource changed'}},409)
                del items[key];return self.send({'state':'Deleting'},202)
            if body['resourceVersion']!=item['metadata']['resourceVersion']:return self.send({'error':{'message':'Resource changed'}},409)
            restart=item['spec'].get('restartToken')!=body['spec'].get('restartToken');item['spec']=body['spec'];item['metadata']['generation']+=1;item['metadata']['resourceVersion']=str(int(item['metadata']['resourceVersion'])+1);observe(item,restart);return self.send({'resource':item})
        return self.send({})
    do_POST=mutation
    do_PUT=mutation
    do_PATCH=mutation
    do_DELETE=mutation
