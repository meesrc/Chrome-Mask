#!/usr/bin/env python3
"""指纹审计服务器。

必须走真实 HTTP 而不是 file:// —— 出站请求头（Sec-CH-UA / User-Agent / Accept-Language）
只有在真实请求里才看得到，而这几处正是 JS 注入方案覆盖不到的地方。

同时从三个上下文采集 JS 侧的值：主线程 / DedicatedWorker / 嵌套 iframe。
三者不一致就是可被检测的破绽。
"""
import json
import sys
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 8899
OUT = sys.argv[2] if len(sys.argv) > 2 else "audit_result.json"

captured = {"headers": {}, "js": None}
done = threading.Event()

PAGE = r"""<!doctype html><html><body><div id=s>running</div><script>
function heads(){return ['userAgent','platform','hardwareConcurrency','deviceMemory','language','languages','vendor','webdriver','maxTouchPoints','pdfViewerEnabled','doNotTrack'];}
async function snap(nav, label){
  var o={ctx:label};
  o.userAgent=nav.userAgent; o.platform=nav.platform;
  o.hardwareConcurrency=nav.hardwareConcurrency; o.deviceMemory=nav.deviceMemory;
  o.language=nav.language; o.languages=(nav.languages||[]).join(',');
  o.vendor=nav.vendor; o.webdriver=nav.webdriver;
  o.timezone=Intl.DateTimeFormat().resolvedOptions().timeZone;
  if(nav.userAgentData){
    o.brands=JSON.stringify(nav.userAgentData.brands);
    o.mobile=nav.userAgentData.mobile;
    try{var h=await nav.userAgentData.getHighEntropyValues(["platform","platformVersion","architecture","bitness","model","uaFullVersion","fullVersionList"]);
      o.platformVersion=h.platformVersion; o.architecture=h.architecture; o.bitness=h.bitness;
      o.uaFullVersion=h.uaFullVersion; o.model=h.model;
    }catch(e){o.he_err=String(e);}
  } else o.userAgentData='ABSENT';
  return o;
}
function workerSnap(){
  return new Promise(function(res){
    var src="self.onmessage=async function(){var o={ctx:'worker'};var n=navigator;"+
      "o.userAgent=n.userAgent;o.platform=n.platform;o.hardwareConcurrency=n.hardwareConcurrency;"+
      "o.deviceMemory=n.deviceMemory;o.language=n.language;o.languages=(n.languages||[]).join(',');"+
      "o.timezone=Intl.DateTimeFormat().resolvedOptions().timeZone;"+
      "if(n.userAgentData){o.brands=JSON.stringify(n.userAgentData.brands);o.mobile=n.userAgentData.mobile;"+
      "try{var h=await n.userAgentData.getHighEntropyValues(['platform','platformVersion','architecture','bitness','uaFullVersion']);"+
      "o.platformVersion=h.platformVersion;o.architecture=h.architecture;o.bitness=h.bitness;o.uaFullVersion=h.uaFullVersion;}catch(e){o.he_err=String(e);}}else o.userAgentData='ABSENT';"+
      "try{await fetch('/worker-fetch');}catch(e){}"+
      "postMessage(o);};";
    var w=new Worker(URL.createObjectURL(new Blob([src],{type:'text/javascript'})));
    w.onmessage=function(e){res(e.data);}; w.postMessage(1);
    setTimeout(function(){res({ctx:'worker',error:'timeout'});},8000);
  });
}
function iframeSnap(){
  return new Promise(function(res){
    var f=document.createElement('iframe'); f.src='/iframe';
    f.onload=function(){
      try{
        var n=f.contentWindow.navigator;
        var o={ctx:'iframe',userAgent:n.userAgent,platform:n.platform,
          hardwareConcurrency:n.hardwareConcurrency,deviceMemory:n.deviceMemory,
          language:n.language,languages:(n.languages||[]).join(','),vendor:n.vendor,
          webdriver:n.webdriver,
          timezone:f.contentWindow.Intl.DateTimeFormat().resolvedOptions().timeZone,
          screen:f.contentWindow.screen.width+'x'+f.contentWindow.screen.height,
          fakeShadowRoot:('fakeShadowRoot' in f.contentWindow.Element.prototype)};
        if(n.userAgentData){o.brands=JSON.stringify(n.userAgentData.brands);}
        res(o);
      }catch(e){res({ctx:'iframe',error:String(e)});}
    };
    document.body.appendChild(f);
    setTimeout(function(){res({ctx:'iframe',error:'timeout'});},8000);
  });
}
function gl(){
  var o={};
  for (var name of ['webgl2','webgl','experimental-webgl']){
    var c=document.createElement('canvas'); var g=null;
    try{g=c.getContext(name);}catch(e){}
    if(g){var d=g.getExtension('WEBGL_debug_renderer_info');
      o.api=name;
      o.vendor=g.getParameter(g.VENDOR); o.renderer=g.getParameter(g.RENDERER);
      if(d){o.unmaskedVendor=g.getParameter(d.UNMASKED_VENDOR_WEBGL);
            o.unmaskedRenderer=g.getParameter(d.UNMASKED_RENDERER_WEBGL);}
      o.version=g.getParameter(g.VERSION);
      try{var px=new Uint8Array(4);g.clearColor(0.3,0.6,0.9,1);g.clear(g.COLOR_BUFFER_BIT);
        g.readPixels(0,0,1,1,g.RGBA,g.UNSIGNED_BYTE,px);o.readPixels=Array.from(px).join(',');}catch(e){}
      return o;}
  }
  o.error='no WebGL context'; return o;
}
function canvasHash(){
  try{var c=document.createElement('canvas');c.width=280;c.height=60;var x=c.getContext('2d');
  x.textBaseline='alphabetic';x.font='16px Arial';x.fillStyle='#f60';x.fillRect(10,5,120,25);
  x.fillStyle='#069';x.fillText('Cwm fjordbank glyphs vext quiz 😃',4,40);
  x.strokeStyle='rgba(0,255,0,0.6)';x.arc(60,30,20,0,Math.PI*2);x.stroke();
  var d=c.toDataURL();var h=0;for(var i=0;i<d.length;i++){h=(h*31+d.charCodeAt(i))>>>0;}
  return h.toString(16);}catch(e){return 'err:'+e;}
}
async function audioHash(){
  try{var ctx=new OfflineAudioContext(1,5000,44100);
  var osc=ctx.createOscillator();osc.type='triangle';osc.frequency.value=10000;
  var comp=ctx.createDynamicsCompressor();
  osc.connect(comp);comp.connect(ctx.destination);osc.start(0);
  var buf=await ctx.startRendering();var d=buf.getChannelData(0);
  var s=0;for(var i=0;i<d.length;i++)s+=Math.abs(d[i]);
  return s.toFixed(8);}catch(e){return 'err:'+e;}
}
function rects(){
  try{var e=document.createElement('div');e.style.cssText='position:absolute;left:13.7px;top:9.3px;width:117.31px;height:41.17px';
  document.body.appendChild(e);var r=e.getBoundingClientRect();
  return [r.x,r.y,r.width,r.height].map(function(v){return v.toFixed(6);}).join(',');}catch(e){return 'err';}
}
function fonts(){
  try{var c=document.createElement('canvas').getContext('2d');
  var out=[];['Arial','Times New Roman','Courier New','Segoe UI','MS Gothic'].forEach(function(f){
    c.font='32px "'+f+'"';out.push(f+'='+c.measureText('mmmmmmmmmmlli').width.toFixed(4));});
  return out.join(' ');}catch(e){return 'err';}
}
(async function(){
  var main=await snap(navigator,'main');
  main.screen=screen.width+'x'+screen.height;
  main.availScreen=screen.availWidth+'x'+screen.availHeight;
  main.colorDepth=screen.colorDepth; main.pixelDepth=screen.pixelDepth;
  main.devicePixelRatio=devicePixelRatio;
  main.maxTouchPoints=navigator.maxTouchPoints;
  main.pdfViewerEnabled=navigator.pdfViewerEnabled;
  main.doNotTrack=navigator.doNotTrack;
  main.plugins=navigator.plugins.length;
  main.fakeShadowRoot=('fakeShadowRoot' in Element.prototype);
  main.chromeKeys=window.chrome?Object.keys(window.chrome).join(','):'NONE';
  main.outerSize=outerWidth+'x'+outerHeight;
  var v=document.createElement('video'),a=document.createElement('audio');
  main.h264=v.canPlayType('video/mp4; codecs="avc1.42E01E"')||'NO';
  main.aac=a.canPlayType('audio/mp4; codecs="mp4a.40.2"')||'NO';
  main.webgl=gl(); main.canvasHash=canvasHash(); main.audioHash=await audioHash();
  main.clientRects=rects(); main.fontMetrics=fonts();
  var w=await workerSnap();
  var f=await iframeSnap();
  await fetch('/result',{method:'POST',headers:{'Content-Type':'application/json'},
    body:JSON.stringify({main:main,worker:w,iframe:f})});
  document.getElementById('s').textContent='done';
})();
</script></body></html>"""
PAGE = PAGE.encode("utf-8")

IFRAME = b"<!doctype html><html><body>iframe</body></html>"
WORKER_OK = b"ok"


class H(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def _hdrs(self, tag):
        captured["headers"][tag] = {k: v for k, v in self.headers.items()}

    def do_GET(self):
        if self.path.startswith("/audit"):
            self._hdrs("main-document")
            body = PAGE
        elif self.path.startswith("/iframe"):
            self._hdrs("iframe-document")
            body = IFRAME
        elif self.path.startswith("/worker-fetch"):
            self._hdrs("worker-fetch")
            body = WORKER_OK
        else:
            self.send_response(404)
            self.end_headers()
            return
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Accept-CH",
                         "Sec-CH-UA-Platform-Version, Sec-CH-UA-Arch, Sec-CH-UA-Bitness, "
                         "Sec-CH-UA-Full-Version-List, Sec-CH-UA-Model")
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        n = int(self.headers.get("Content-Length", 0))
        captured["js"] = json.loads(self.rfile.read(n).decode("utf-8"))
        self._hdrs("xhr-post")
        self.send_response(200)
        self.send_header("Content-Length", "2")
        self.end_headers()
        self.wfile.write(b"ok")
        done.set()


srv = HTTPServer(("127.0.0.1", PORT), H)
threading.Thread(target=srv.serve_forever, daemon=True).start()
done.wait(timeout=90)
srv.shutdown()
with open(OUT, "w", encoding="utf-8") as fh:
    json.dump(captured, fh, ensure_ascii=False, indent=1)
print("captured" if captured["js"] else "TIMEOUT-no-js-result")
