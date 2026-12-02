const el = id => document.getElementById(id);
const currency = new Intl.NumberFormat('en-SG', {style:'currency',currency:'SGD'});
const money = cents => currency.format(cents / 100);
const cart = new Map();
const notices = message => { el('notice').textContent = message; };
let placing = false;

async function api(path, options = {}) {
  const response = await fetch(path, options);
  const value = await response.json();
  if (!response.ok) throw new Error(value.error || 'Request failed');
  return value;
}
function node(tag, text) {
  const element = document.createElement(tag);
  element.textContent = text;
  return element;
}
function button(label, action) {
  const control = node('button',label);
  control.type = 'button';
  control.addEventListener('click', action);
  return control;
}
async function loadMenu() {
  el('menu').replaceChildren(node('p','Loading menu…'));
  el('reload-menu').hidden = true;
  try {
    const items = await api('/api/menu');
    el('menu').replaceChildren(...items.map(item => {
      const card = node('article','');
      card.append(node('strong',item.name + ' · ' + money(item.price)),node('p',item.description),
        button('Add to cart',() => { if (!placing) setQuantity(item,(cart.get(item.id)?.quantity || 0)+1); }));
      return card;
    }));
  } catch (error) {
    el('menu').replaceChildren(node('p',error.message));
    el('reload-menu').hidden = false;
  }
}
function setQuantity(item, quantity) {
  if (placing) return;
  if (quantity > 10) { notices('Maximum 10 of each item.'); return; }
  if (quantity <= 0) cart.delete(item.id);
  else cart.set(item.id,{...item,quantity});
  renderCart();
}
function renderCart() {
  const entries = [...cart.values()];
  el('cart').replaceChildren(...entries.map(item => {
    const row = node('div','');
    row.className = 'cart-row';
    const minus = button('−',() => setQuantity(item,item.quantity-1));
    const plus = button('+',() => setQuantity(item,item.quantity+1));
    minus.setAttribute('aria-label','Remove one '+item.name);
    plus.setAttribute('aria-label','Add one '+item.name);
    row.append(node('span',item.name+' × '+item.quantity),minus,plus);
    return row;
  }));
  if (!entries.length) el('cart').append(node('p','Your cart is empty.'));
  el('total').textContent = 'Total ' + money(entries.reduce((sum,item) => sum+item.price*item.quantity,0));
  el('place').disabled = placing || !entries.length;
}
function orderCard(order) {
  const card = node('article','');
  card.append(node('strong','#'+order.id.slice(0,8)+' · '+order.status.replaceAll('_',' ')+' · '+money(order.total)),
    node('p',new Date(order.created).toLocaleString()),
    node('p',order.items.map(item=>item.name+' × '+item.quantity).join(', ')));
  return card;
}
async function history() {
  try {
    const orders = await api('/api/orders');
    el('history').replaceChildren(...orders.map(order => {
      const card = orderCard(order);
      if (order.status === 'PAYMENT_FAILED') card.append(button('Retry payment',async event => {
        event.currentTarget.disabled = true;
        try { showResult(await api('/api/orders/'+order.id+'/retry',{method:'POST'})); }
        catch(error) { notices(error.message); }
        await history();
      }));
      return card;
    }));
    if (!orders.length) el('history').append(node('p','No orders yet.'));
  } catch(error) { el('history').replaceChildren(node('p',error.message)); }
}
function showResult(order) {
  notices(order.status === 'PAID' ? 'Payment approved. Your order is confirmed.' : 'Payment failed or is unavailable. Retry from order history.');
}
el('place').addEventListener('click',async () => {
  placing = true;
  renderCart();
  notices('Placing your order…');
  try {
    const items = [...cart.values()].map(({id,quantity})=>({id,quantity}));
    const order = await api('/api/orders',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({items})});
    cart.clear();
    showResult(order);
    await history();
  } catch(error) { notices(error.message); }
  finally { placing = false; renderCart(); }
});
async function kitchen(event) {
  event?.preventDefault();
  const headers = {'Authorization':'Bearer '+el('token').value,'Content-Type':'application/json'};
  try {
    const orders = await api('/api/staff/orders',{headers});
    el('staff').replaceChildren(...orders.map(order=>{
      const card = orderCard(order);
      const next = {PAID:'PREPARING',PREPARING:'READY',READY:'COLLECTED'}[order.status];
      if (next) card.append(button('Mark '+next.toLowerCase(),async event=>{
        event.currentTarget.disabled = true;
        try {
          await api('/api/staff/orders/'+order.id,{method:'PATCH',headers,body:JSON.stringify({status:next})});
          await kitchen();
          await history();
        } catch(error) { notices(error.message); await kitchen(); }
      }));
      return card;
    }));
    if (!orders.length) el('staff').append(node('p','No paid orders.'));
  } catch(error) { el('staff').replaceChildren(node('p',error.message)); }
}
el('refresh').addEventListener('click',history);
el('reload-menu').addEventListener('click',loadMenu);
el('staff-form').addEventListener('submit',kitchen);
renderCart();
loadMenu();
history();
