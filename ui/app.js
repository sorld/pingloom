'use strict';

const $ = id => document.getElementById(id);
const all = selector => [...document.querySelectorAll(selector)];
const labels = ['Шлюз', 'Cloudflare', 'Google', 'Сервер игры'];
const icons = ['router','globe','globe','pad'];
const key = location.hash.slice(1) || sessionStorage.getItem('access');
if (key) sessionStorage.setItem('access', key);
history.replaceState(null,'',location.pathname);
let data, engine, marker, notice, lastMode, pulling = false;
let selected = 1, interval = 60, tab = 'monitor', stats = [], points = [], configLoaded = false;
let offline = '', failures = 0, watching, reconnect, leaving = false, inFlight;
const headers = {'X-Pingloom':key||'','Content-Type':'application/json'};
const icon = name => '<svg aria-hidden="true"><use href="#'+name+'"/></svg>';
const stamp = t => new Date(t).toLocaleTimeString('ru-RU',{hour12:false});
const num = (v,decimals=0) => v<0 ? '—' : v.toFixed(decimals).replace('.',',');
const rtt = (n,d=0) => n>=0 && n<1 ? '<1' : num(n,d);
const ms = (n,d=0) => n<0 ? '—' : rtt(n,d)+' мс';
const jitter = n => n<0 ? '—' : num(n,1)+' мс';
const loss = v => v < 0 ? '—' : num(v, v && v<100 ? 1:0)+'%';
const uiColor = name => getComputedStyle(document.documentElement).getPropertyValue('--'+name).trim();

function tell(text) {
  $('toast').textContent = text;
  $('toast').hidden = false;
  clearTimeout(notice);
  notice = setTimeout(()=>{$('toast').hidden=true;},2700);
}

async function post(route,body={},binary=false) {
  const res = await fetch('/'+route, {
    method:'POST',headers,
    body:JSON.stringify(body),cache:'no-store',signal:route.startsWith('state?') ? inFlight.signal : AbortSignal.timeout(6500)
  });
  if (!res.ok) {
    if (res.status===403) throw Object.assign(new Error('Сеанс закрыт. Открой Pingloom из меню "Пуск".'),{closed:true});
    const obj=await res.json().catch(()=>({}));
    throw new Error(obj.error||'Запрос не выполнен');
  }
  return binary ? res.blob() : res.json();
}

function setTab(name) {
  tab=name;
  for (const btn of all('[data-tab]')) {
    if (btn.dataset.tab===name) btn.setAttribute('aria-current','page');
    else btn.removeAttribute('aria-current');
    $(btn.dataset.tab).hidden = btn.dataset.tab!==name;
  }
  if (name==='game' && data && !offline) {
    updateMode();
    post('processes').then(files=>{
      $('processes').replaceChildren(...files.map(f=>new Option(f,f)));
    }).catch(e=>tell(e.message));
  }
  render();
}
for(const btn of all('[data-tab]'))btn.onclick=()=>setTab(btn.dataset.tab);
$('openEvents').onclick=()=>setTab('events');
for (const btn of all('[data-seconds]')) btn.onclick=()=>{
  interval=Number(btn.dataset.seconds);
  for(const other of all('[data-seconds]'))other.setAttribute('aria-pressed',String(btn===other));
  marker=null;render();
};

function theme(value) {
  document.documentElement.dataset.theme=value;
  $('theme').innerHTML=icon(value==='dark'?'sun':'moon');
  render();
}
$('theme').onclick=()=>theme(document.documentElement.dataset.theme==='dark'?'light':'dark');

async function act(action,value='') {
  await post('action',{action,value});
  await refresh();
}
$('pauseBtn').onclick=()=>act('pause').catch(e=>tell(e.message));
$('resetBtn').onclick=()=>$('resetDialog').showModal();
$('mark').onclick=()=>act('mark').then(()=>tell('Отметка добавлена в журнал')).catch(e=>tell(e.message));
$('confirmReset').onclick=async()=>{
  try {await act('reset');$('resetDialog').close();} catch(e){tell(e.message);}
};
$('editTarget').onclick=()=>{
  $('target').value=data.Nodes[3]||'';
  $('targetError').textContent='';
  $('targetDialog').showModal();
  $('target').focus();
};
$('targetForm').onsubmit=async e=>{
  e.preventDefault();
  const ip=$('target').value.trim();
  try {
    await act('target',ip);
    selected=ip?3:1;
    $('targetDialog').close();
    render();
  } catch(err){$('targetError').textContent=err.message;}
};
for(const btn of all('[data-close]'))btn.onclick=()=>btn.closest('dialog').close();
$('export').onclick=async()=>{
  try {
    const blob=await post('csv',{},true);
    const a=document.createElement('a');
    a.href=URL.createObjectURL(blob);
    a.download='Pingloom-'+(data.Demo?'demo-':'')+new Date().toISOString().slice(0,19).replaceAll(':','-')+'.csv';
    a.click();setTimeout(()=>URL.revokeObjectURL(a.href),3000);
  } catch(e){tell(e.message);}
};

function updateMode() {
  const state=data.Mode.Status||'off',active=['active','starting','stopping'].includes(state);
  $('activeMode').hidden=state!=='active';
  $('modeBadge').textContent=({active:'Включен',starting:'Запуск',stopping:'Завершение',error:'Ошибка',off:'Выключен'})[state];
  $('modeBadge').style.color=state==='active'?'var(--good)':state==='error'?'var(--bad)':'';
  $('modeMessage').textContent=data.Demo?'Демонстрация. Изменения сети отключены.':
    data.Mode.Message || 'Дополнительные правила Windows не применены.';
  $('settings').disabled=active;
  $('toggleMode').disabled=data.Demo || state==='stopping';
  $('toggleMode').textContent=active?'Выключить режим':'Включить режим';
  const choices=data.Network.Others||[];
  const items=JSON.stringify(choices);
  if ($('standby').dataset.list!==items) {
    const old=$('standby').value;
    $('standby').replaceChildren(new Option('Не использовать','0'),
      ...choices.map(a=>new Option(a.Name+' · '+a.IP,a.Index)));
    if (choices.some(a=>String(a.Index)===old))$('standby').value=old;
    $('standby').dataset.list=items;
  }
  if (active && !configLoaded) {
    const cfg=data.Mode.Config;
    $('gameName').value=cfg.Game;
    $('background').value=cfg.Background;
    $('rate').value=cfg.Limit||5;
    $('standby').value=String(cfg.Reserve);
    configLoaded=true;
  }
  if (!active) configLoaded=false;
  $('standby').disabled=!data.Nodes[3] || choices.length===0;
  $('fallbackNote').textContent=!data.Nodes[3]?'Сначала добавь IPv4 игры в разделе мониторинга.':
    choices.length?'При сбое основного канала резерв будет использоваться только для '+data.Nodes[3]+'.':
    'Второго подключения с IPv4 и шлюзом пока нет.';
  if ($('standby').disabled)$('standby').value='0';
}

$('modeForm').onsubmit=async e=>{
  e.preventDefault();
  try {
    if (['active','starting'].includes(data.Mode.Status)) await post('disable');
    else {
      await post('enable',{Game:$('gameName').value.trim(),Background:$('background').value.trim(),
        Limit:Number($('rate').value),Reserve:Number($('standby').value)});
    }
    await refresh();
  }catch(err){tell(err.message);}
};

// Коды совпадают с Window::diagnosis. Ни один таймаут ICMP сам по себе не доказывает потерю игровых пакетов.
const messages=[
  ['Собираем данные','Для сравнения нужно не менее 8 измерений.','tone'],
  ['Нет измерений','Проверь сетевой адаптер и доступность адреса. Ошибки локального API не учитываются как потери.','warn'],
  ['Проверь локальную сеть','Шлюз и оба контрольных адреса одновременно пропустили ответы. Сравни измерения на другом подключении.','bad'],
  ['Таймауты внешних узлов','Оба внешних узла не ответили одновременно, а шлюз был доступен. Проверь нагрузку на канал.','warn'],
  ['Нет ответов ICMP','Узел может блокировать ping. Проверь доступность в игре и сравни с другими адресами.','warn'],
  ['Есть таймауты','Узел пропустил часть ответов. Сравни графики других адресов в те же моменты.','warn'],
  ['Пинг нестабилен','Есть скачки задержки. Проверь фоновую отдачу и сравни пинг до шлюза.','warn'],
  ['Адрес отвечает','За выбранный интервал на этом узле нет таймаутов и крупных скачков задержки.','good'],
  ['Все ответы быстрее 1 мс','Такой ICMP-ответ может быть локальным. По нему нельзя оценить путь до внешнего узла.','warn'],
  ['Есть сбои на другом узле','Этот адрес отвечает ровно. Сравни его с другими строками.','warn']
];

function diagnostic(code) {
  const route=data.Routes?.[selected]||data.Network.Active;
  let [title,note,color]=messages[code];
  const tunnel=route.Tunnel;
  const split=data.Routes?.[1]?.Index!==data.Routes?.[2]?.Index;
  if((code===2||code===3) && (split||data.Network.Active.Tunnel)) {
    title='Совпали таймауты';
    note=split?'Контрольные адреса идут через разные адаптеры. По совпадению таймаутов место сбоя определить нельзя.':
      'Шлюз принадлежит туннелю. Эти пробы не показывают состояние домашнего роутера.';
  } else if (code===8 && tunnel) {
    title='Возможен локальный ответ';
    note='Все ICMP-ответы быстрее 1 мс. Их мог вернуть сам туннель. Задержка до '+labels[selected]+' не подтверждена.';
  } else if (code===7 && tunnel) {
    title=selected===0?'Отвечает шлюз туннеля':'Узел отвечает через туннель';
    note=selected===0?'Это виртуальный шлюз. Его пинг не показывает качество Wi-Fi или кабеля.':
      'Туннель может сам отвечать на ICMP. Сравни с остальными адресами и показаниями в игре.';
    color='tone';
  }
  const other=[1,2,3].filter(i=>i!==selected&&data.Nodes[i]&&stats[i][6]>0)
    .sort((a,b)=>stats[b][4]-stats[a][4]||stats[b][8]-stats[a][8])
    .find(i=>stats[i][5]>0 || stats[i][8]-stats[i][1]>=30 || stats[i][3]>12);
  if(data.Paused) {
    title='Измерения на паузе';
    note='На графике и в таблице показаны данные до паузы.';
    color='tone';
  }
  const link=$('otherNode');
  link.hidden=other===undefined||data.Paused;
  if(!link.hidden) {
    const s=stats[other];
    const problem=s[5]>0?(s[0]<0?'нет ответа':ms(s[0]))+' · '+loss(s[4])+' потерь ICMP':
      s[8]-s[1]>=30?'пик '+ms(s[8]):'джиттер '+jitter(s[3]);
    link.textContent=labels[other]+' · '+problem;
    link.onclick=()=>{selected=other;marker=null;render();};
  }
  $('finding').textContent=title;
  $('advice').textContent=note;
  $('finding').parentElement.style.color='var(--'+color+')';
}

// Разовая проверка привязана к адресу и маршруту. При смене сети
// отбрасываем и прошлый результат, и запоздалый ответ на старый запрос.
let checkPath='',checking=false;
function displayCheck() {
  const available=data && !offline && !data.Demo && !data.Paused && tab==='monitor' && (selected===1 || selected===2);
  const path=available?JSON.stringify([data.Start,selected,data.RouteSince?.[selected],data.Routes?.[selected]]):'';
  if(path!==checkPath){
    $('checkResult').hidden=true;
    checkPath=path;
  }
  $('check').hidden=!available;
  $('check').disabled=checking;
  $('check').textContent=checking?'Проверяем...':'Проверить TLS';
}

$('check').onclick=async()=>{
  if(checking || !checkPath)return;
  const path=checkPath;
  checking=true;
  $('checkResult').hidden=true;
  displayCheck();
  let result;
  try {
    const reply=await post('check',{Node:selected});
    result='TCP + TLS · '+ms(reply.ms)+' · '+stamp(Date.now())+'\nВремя подключения с проверкой сертификата. В статистику пинга не входит.';
  } catch(e) {
    result=e instanceof TypeError || e.name==='TimeoutError'?'Нет результата проверки. Повтори попытку.':e.message;
  } finally {
    checking=false;
    displayCheck();
    if(path===checkPath) {
      $('checkResult').textContent=result;
      $('checkResult').hidden=false;
    }
  }
};

function updateStats() {
  const end=data.Points.at(-1)?.Time || Date.now();
  points=data.Points.filter(p=>p.Time>end-interval*1000);
  engine.reset();
  for (const p of points) engine.sample(...p.Values);
  const code=engine.evaluate(selected);
  stats=labels.map((_,i)=>Array.from({length:9},(_,j)=>engine.metric(i,j)));
  const s=stats[selected];
  $('selected').textContent=labels[selected];
  $('address').textContent=data.Nodes[selected] || 'Адрес не определен';
  $('rtt').textContent=rtt(s[0]);
  $('jitter').textContent=num(s[3],1);
  $('loss').textContent=num(s[4],1);
  $('loss').style.color=s[4]>0?'var(--bad)':'';
  $('p95').textContent=rtt(s[2]);
  $('median').textContent='Медиана '+ms(s[1],s[1]%1?1:0);
  $('sent').textContent=s[6]+' проб · без ответа '+s[5];
  diagnostic(code);
  $('editTarget').innerHTML=data.Nodes[3]?icon('edit')+'Изменить сервер':icon('plus')+'Добавить сервер';
  let rows=$('hostRows');
  for(let i=0;i<4;i++){
    let row=rows.children[i];
    if(!row){
      row=rows.insertRow();
      row.dataset.host=i;
      for(let j=0;j<6;j++)row.insertCell();
      row.cells[0].innerHTML='<button>'+icon(icons[i])+labels[i]+'</button>';
      row.onclick=()=>{selected=i;marker=null;render();};
    }
    row.hidden=i===3&&!data.Nodes[i];
    row.classList.toggle('focus',selected===i);
    const button=row.cells[0].firstChild;
    if(button.textContent!==labels[i])button.innerHTML=icon(icons[i])+labels[i];
    const path=data.Routes?.[i];
    row.title=path?.Name?(path.Tunnel?'Туннель · ':'')+path.Name:'';
    row.cells[0].firstChild.setAttribute('aria-pressed',String(selected===i));
    const a=stats[i];
    [data.Nodes[i]||'—',ms(a[0]),ms(a[1],a[1]%1?1:0),jitter(a[3]),loss(a[4])].forEach((value,j)=>{row.cells[j+1].textContent=value;});
    row.cells[5].style.color=a[4]>0?'var(--bad)':'';
  }
  draw();
}

function draw() {
  if (!data || tab!=='monitor' || !stats.length)return;
  const canvas=$('chart'),ctx=canvas.getContext('2d');
  const w=canvas.clientWidth,h=canvas.clientHeight,r=Math.min(devicePixelRatio,3);
  if (!w || !h)return;
  if (canvas.width!==Math.round(w*r)||canvas.height!==Math.round(h*r)){
    canvas.width=Math.round(w*r);canvas.height=Math.round(h*r);
  }
  ctx.setTransform(r,0,0,r,0,0);
  ctx.clearRect(0,0,w,h);
  const top=12,bottom=h-27,right=w-12,left=43;
  const end=points.at(-1)?.Time||Date.now();
  const start=end-interval*1000;
  const max=stats[selected][8];
  const scale=[5,10,20,40,60,80,100,150,200,300,400,600,800,1000].find(x=>x>=max*1.12)||1000;
  const x=t=>left+(right-left)*(t-start)/(end-start);
  const y=v=>bottom-(bottom-top)*Math.min(scale,Math.max(0,v))/scale;
  const ink=uiColor('muted'),grid=uiColor('grid'),accent=uiColor('accent'),bad=uiColor('bad');
  const line=(x1,y1,x2,y2,c,weight=1)=>{
    ctx.beginPath();ctx.moveTo(x1,y1);ctx.lineTo(x2,y2);ctx.strokeStyle=c;ctx.lineWidth=weight;ctx.stroke();
  };
  ctx.font='11px "Segoe UI",Inter,Arial,sans-serif';
  ctx.textAlign='right';ctx.textBaseline='middle';ctx.fillStyle=ink;
  const divisions=scale===5||scale===10||scale===150?5:4;
  for(let i=0;i<=divisions;i++){
    const v=i*scale/divisions,py=Math.floor(y(v))+.5;
    ctx.fillText(v===0 && max===0 ? '<1' : v, left-12,py);
    line(left,py,right,py,grid);
  }
  const ticks=w>750?6:w>490?4:3;
  for(let i=0;i<=ticks;i++){
    const t=start+(end-start)*i/ticks;
    const px=x(t);
    ctx.textAlign=i===ticks?'right':i===0?'left':'center';
    ctx.fillText(stamp(t),px,h-9);
  }
  const fill=uiColor('fill');
  const shade=ctx.createLinearGradient(0,top,0,bottom);
  shade.addColorStop(0,'rgba('+fill+',.26)');shade.addColorStop(1,'rgba('+fill+',.015)');
  let segment=[];
  const paint=()=>{
    if(!segment.length)return;
    const trace=new Path2D();
    for(const [x0,y0] of segment)trace.lineTo(x0,y0);
    ctx.beginPath();ctx.strokeStyle=accent;ctx.lineWidth=1.85;ctx.lineJoin='round';ctx.stroke(trace);
    trace.lineTo(segment.at(-1)[0],bottom);trace.lineTo(segment[0][0],bottom);trace.closePath();ctx.fillStyle=shade;ctx.fill(trace);
    if(segment.length===1){ctx.fillStyle=accent;ctx.fillRect(segment[0][0]-1.5,segment[0][1]-1.5,3,3);}
    segment=[];
  };
  for (const p of points) {
    const v=p.Values[selected],px=x(p.Time);
    if(v<0){
      paint();
      if(v===-1){
        line(px,top,px,bottom,bad+'44',1);
        line(px,bottom-12,px,bottom,bad,3);
      }
    }else segment.push([px,y(v)]);
  }
  paint();
  for (const event of data.Logs) if (event.Type==='mark'&&event.Time>=start&&event.Time<=end){
    const px=x(event.Time);
    ctx.setLineDash([2,4]);line(px,top,px,bottom,ink);ctx.setLineDash([]);
    ctx.fillStyle=ink;ctx.fillRect(px,top,7,5);
  }
  const tip=$('tooltip');
  let sample=points.at(-1);
  tip.hidden=true;
  if(marker!=null && sample){
    sample=points.reduce((best,p)=>Math.abs(x(p.Time)-marker)<Math.abs(x(best.Time)-marker)?p:best,sample);
    const px=x(sample.Time),value=sample.Values[selected];
    line(px,top,px,bottom,ink);
    tip.hidden=false;
    tip.textContent=stamp(sample.Time)+'\n'+(value===-1?'Таймаут':value===-2?'Нет пробы':ms(value));
    tip.style.left=Math.max(0,px+tip.offsetWidth+15>w?px-tip.offsetWidth-12:px+12)+'px';
    tip.style.top=Math.max(0,Math.min(h-tip.offsetHeight-25,y(value)-tip.offsetHeight-8))+'px';
  }
  if(sample && sample.Values[selected]>=0){
    const px=x(sample.Time),py=y(sample.Values[selected]);
    ctx.fillStyle=accent;ctx.beginPath();ctx.arc(px,py,3.8,0,Math.PI*2);ctx.fill();
    ctx.strokeStyle=uiColor('bg');ctx.lineWidth=1.4;ctx.stroke();
  }
  if (!points.length || max<0){
    ctx.textAlign='center';ctx.fillStyle=ink;ctx.font='13px "Segoe UI",Inter,sans-serif';
    ctx.fillText(!points.length?'Ждем первый ответ':'Нет данных о задержке',w/2,y(scale*.55));
  }
}
$('chart').onpointermove=e=>{marker=e.offsetX;draw();};
$('chart').onpointerleave=()=>{marker=null;draw();};
window.addEventListener('resize',draw);

function logs() {
  const entries=data.Logs.map(e=>({time:e.Time,name:e.Type==='mark'?'Метка':'Сеанс',text:e.Text,color:e.Type==='mark'?'accent':'tone'}));
  for (let i=0;i<4;i++){
    let last=-2;
    for(const p of data.Points){
      const v=p.Values[i];
      if(v===-1&&last!==-1)entries.push({time:p.Time,name:labels[i],text:'Нет ответа за 800 мс',color:'bad'});
      if(v>=0&&last===-1)entries.push({time:p.Time,name:labels[i],text:'Ответ получен, '+ms(v),color:'good'});
      if(v>=0&&last>=0&&v-last>=30)entries.push({time:p.Time,name:labels[i],text:'Скачок с '+ms(last)+' до '+ms(v),color:'warn'});
      last=v;
    }
  }
  const sorted=entries.sort((a,b)=>b.time-a.time).slice(0,200);
  $('counts').textContent='Показано событий · '+sorted.length;
  $('log').replaceChildren(...sorted.map(item=>{
    const li=document.createElement('li'),t=document.createElement('time'),b=document.createElement('b'),text=document.createElement('span');
    t.textContent=stamp(item.time);b.textContent=item.name;text.textContent=item.text;text.style.color='var(--'+item.color+')';
    li.append(t,b,text);return li;
  }));
}

function render(){
  if(!data) { displayConnection(); return; }
  $('demo').hidden=!data.Demo;
  labels[0]=data.Network.Active.Tunnel?'Шлюз туннеля':'Шлюз';
  if (selected===3 && !data.Nodes[3])selected=1;
  const route=data.Routes?.[tab==='monitor'?selected:1]||data.Network.Active;
  $('adapter').textContent=route.Name?(route.Tunnel?'Туннель · ':'')+route.Name:'Маршрут не определен';
  $('activity').textContent=data.Paused?'На паузе':'Идет замер';
  $('live').classList.toggle('stopped',data.Paused);
  $('pauseBtn').innerHTML=icon(data.Paused?'play':'pause')+'<span>'+(data.Paused?'Продолжить':'Пауза')+'</span>';
  $('pauseBtn').setAttribute('aria-label',data.Paused?'Продолжить':'Пауза');
  const duration=Math.max(0,Math.floor(((data.Points.at(-1)?.Time ||data.Start)-data.Start)/1000));
  $('elapsed').textContent=[Math.floor(duration/3600),Math.floor(duration/60)%60,duration%60].map(n=>String(n).padStart(2,'0')).join(':');
  updateMode();
  if(tab==='monitor')updateStats();
  if(tab==='events')logs();
  displayConnection();
}

// Состояние панели и качество интернета независимы. Во время разрыва оставляем
// только историю, а команды и текущие показания возвращаем после нового снимка.
function displayConnection() {
  displayCheck();
  // При остановке проб приложение еще принимает команды. Оставляем экспорт
  // истории и возможность снять активные правила игрового режима.
  const stalled=offline==='stalled' && !!data;
  const blocked=!!offline || !data;
  for(const id of ['editTarget','mark','pauseBtn','resetBtn','export','confirmReset'])$(id).disabled=blocked;
  $('targetForm').querySelector('[type=submit]').disabled=blocked;
  $('warning').hidden=!offline;
  document.body.toggleAttribute('data-offline',!!offline);
  if(!blocked)return;
  if(stalled) $('export').disabled=false;
  $('toggleMode').disabled=!(stalled && ['active','starting'].includes(data.Mode.Status));
  $('settings').disabled=true;
  if(!offline)return;
  const time=data?.Points?.at(-1)?.Time;
  const messages={
    closed:'Ключ сеанса недействителен. Открой Pingloom из меню "Пуск".',
    stalled:'Приложение отвечает, но новые измерения пока не поступают.',
    panel:'Ошибка отображения. Обнови окно, если повторная попытка не поможет.',
    transport:'Окно потеряло связь с Pingloom. Повторяем подключение.'+
      (failures>=12?' Если приложение закрыто, запусти его из меню "Пуск".':'')
  };
  $('reason').textContent=messages[offline];
  $('activity').textContent=offline==='transport'?'Переподключение':'Нет новых данных';
  $('live').classList.add('stopped');
  $('otherNode').hidden=true;
  $('finding').textContent='Диагностика приостановлена';
  $('advice').textContent=time?'Последнее измерение в '+stamp(time)+'. На графике сохранена история.':'Ждем данные от приложения.';
  $('finding').parentElement.style.color='var(--warn)';
  if(!stalled) {
    $('activeMode').hidden=true;
    $('modeBadge').textContent='Нет данных';
    $('modeBadge').style.color='var(--muted)';
    $('modeMessage').textContent='Состояние правил Windows неизвестно.';
  }
  for (const id of ['rtt','p95','jitter','loss'])$(id).textContent='—';
  $('loss').style.color='';
  $('sent').textContent=time?'История до '+stamp(time):'';
  $('median').textContent='';
  for (const row of $('hostRows').rows) {
    for(let i=2;i<6;i++)row.cells[i].textContent='—';
    row.cells[5].style.color='';
  }
}

async function refresh(){
  if(pulling || leaving || !engine)return;
  pulling=true;
  inFlight=new AbortController();
  const timer=setTimeout(()=>inFlight.abort(),4500);
  let received=false;
  try {
    const next=await post('state?seconds=900');
    received=true;
    next.Logs??=[];next.Points??=[];
    data=next;
    if(lastMode!==data.Mode.Status&&data.Mode.Status==='error'&&tab!=='game')tell('Проверь настройки игрового режима');
    lastMode=data.Mode.Status;
    failures=0;
    const age=Date.now()-(data.Points.at(-1)?.Time||data.Start);
    offline=!data.Paused && age>6500?'stalled':'';
    render();
  } catch(err){
    if(leaving)return;
    failures++;
    offline=received?'panel':err.closed?'closed':'transport';
    if(received)console.error(err);
    displayConnection();
  } finally {clearTimeout(timer);pulling=false;inFlight=null;}
}

// Долгий запрос подтверждает, что окно еще открыто, даже если Edge остановил
// секундный таймер. Повторное подключение не сбрасывает сеанс и правила Windows.
async function watchWindow() {
  if(watching || leaving || !key || !engine)return;
  clearTimeout(reconnect);
  const controller=watching=new AbortController();
  try {
    const response=await fetch('/window',{method:'POST',headers,signal:controller.signal,cache:'no-store'});
    if(!response.ok)return;
    const reader=response.body.getReader();
    while(!(await reader.read()).done) { /* Данные проб идут через /state. */ }
  } catch {
    // О состоянии сеанса судим по ответам API, а не только по обрыву этого канала.
  } finally {
    if(watching===controller) {
      watching=null;
      if(!leaving)reconnect=setTimeout(watchWindow,2500);
    }
  }
}

function wake(){
  if(!engine || leaving)return;
  watchWindow();
  refresh();
}
$('retry').onclick=()=>{if(engine)wake();else location.reload();};
document.addEventListener('visibilitychange',()=>{if(!document.hidden)wake();});
window.addEventListener('online',wake);
window.addEventListener('pageshow',()=>{leaving=false;wake();});
window.addEventListener('pagehide',e=>{
  if(e.persisted)return;
  leaving=true;
  clearTimeout(reconnect);
  watching?.abort();inFlight?.abort();
  fetch('/leave',{method:'POST',headers,keepalive:true}).catch(()=>{});
});

async function start(){
  displayConnection();
  const response=await fetch('/metrics.wasm');
  engine=(await WebAssembly.instantiate(await response.arrayBuffer())).instance.exports;
  wake();
  setInterval(refresh,1000);
}
start().catch(e=>{
  $('warning').hidden=false;
  $('reason').textContent='Не удалось запустить модуль статистики. '+e.message;
});
