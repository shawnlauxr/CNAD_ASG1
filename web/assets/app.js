const el = id => document.getElementById(id);
const currency = new Intl.NumberFormat('en-SG', {style:'currency',currency:'SGD'});
const money = cents => currency.format(cents / 100);
const cart = new Map();
const notices = message => { el('notice').textContent = message; };
let placing = false;
const trackingPage = Boolean(el('receipt'));
const selectedOrder = trackingPage ? new URLSearchParams(location.search).get('order') : null;
let historyRequest = 0;
let renderedOrders = null;
const retryingOrders = new Set();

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
const menuPresentation = {
  1: {name:'Chicken Rice Bowl', category:'Meals', photo:'chicken.jpg'},
  2: {name:'Mushroom Toast', category:'Meals', photo:'toast.jpg'},
  3: {name:'Iced Kopi', category:'Drinks', photo:'kopi.jpg'},
  4: {name:'Pandan Cake', category:'Desserts', photo:'pandan.jpg'}
};
let menuItems = null;
let category = 'All';

function renderMenu() {
  if (!menuItems) return;
  const query = el('search').value.trim().toLowerCase();
  const cards = [];
  for (const item of menuItems) {
    const presentation = menuPresentation[item.id];
    const match = presentation?.name === item.name ? presentation : null;
    if (category !== 'All' && category !== match?.category) continue;
    if (![item.name,item.description].join(' ').toLowerCase().includes(query)) continue;
    const card = node('article','');
    card.className = 'menu-card';
    const media = node('div','');
    media.className = 'menu-media';
    if (match) {
      const photo = document.createElement('img');
      photo.src = '/assets/' + match.photo;
      photo.alt = '';
      photo.loading = 'lazy';
      media.append(photo);
    }
    const body = node('div','');
    body.className = 'menu-body';
    const footer = node('div','');
    footer.className = 'menu-footer';
    const add = button('+ Add',() => setQuantity(item,(cart.get(item.id)?.quantity || 0)+1));
    add.setAttribute('aria-label','Add '+item.name+' to cart');
    footer.append(node('strong',money(item.price)),add);
    body.append(node('h3',item.name),node('p',item.description),footer);
    card.append(media,body);
    cards.push(card);
  }
  el('menu').replaceChildren(...(cards.length ? cards : [node('p','No menu items match your search.')]));
}

async function loadMenu() {
  el('menu').replaceChildren(node('p','Loading menu…'));
  el('reload-menu').hidden = true;
  try {
    menuItems = await api('/api/menu');
    renderMenu();
  } catch (error) {
    el('menu').replaceChildren(node('p',error.message));
    el('reload-menu').hidden = false;
  }
}

const filters = [...document.querySelectorAll('[data-category]')];
for (const filter of filters) {
  filter.addEventListener('click', () => {
    category = filter.dataset.category;
    for (const chip of filters) chip.setAttribute('aria-pressed', String(chip === filter));
    renderMenu();
  });
}
el('search')?.addEventListener('input',renderMenu);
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
  el('cart-count').textContent = entries.reduce((sum,item) => sum + item.quantity,0);
  el('place').disabled = placing || !entries.length;
}
function orderCard(order) {
  const card = node('article','');
  card.append(node('strong','#'+order.id.slice(0,8)+' · '+order.status.replaceAll('_',' ')+' · '+money(order.total)),
    node('p',new Date(order.created).toLocaleString()),
    node('p',order.items.map(item=>item.name+' × '+item.quantity).join(', ')));
  return card;
}
function pickupDetails(order) {
  const time = order.pickup_at ? new Date(order.pickup_at).toLocaleString() : 'As soon as possible';
  return order.pickup_name ? order.pickup_name + ' · ' + time : time;
}

function itemisedSummary(items, total) {
  const list = node('ul','');
  list.className = 'receipt-lines';
  for (const item of items) {
    list.append(node('li', item.name + ' × ' + item.quantity + ' at ' + money(item.price) +
      ' each — ' + money(item.price * item.quantity)));
  }
  return [list, node('strong','Total ' + money(total))];
}

const stages = ['PAID','PREPARING','READY','COLLECTED'];
const stageNames = {
  PAYMENT_PENDING:'Processing payment',
  PAYMENT_FAILED:'Payment failed',
  PAID:'Paid',
  PREPARING:'Preparing',
  READY:'Ready',
  COLLECTED:'Collected'
};

const waitingMessages = {
  PAID: ["We've got your order!", "The kitchen will start preparing your pickup shortly."],
  PREPARING: ["Your food is on the way to the pickup counter!", "The kitchen is preparing your order. We'll let you know here when it's ready."],
  READY: ["Ready for pickup!", "Head to the Tanjong Table counter and give your pickup name."],
  COLLECTED: ["Order collected", "Thanks for ordering from Tanjong Table."],
  PAYMENT_PENDING: ["Processing payment", "We're waiting for the payment service to respond."],
  PAYMENT_FAILED: ["Payment needs another try", "Your order is saved. Retry payment below."]
};

function trackingURL(id) {
  return '/track?order=' + encodeURIComponent(id);
}

function renderReceipt(order) {
  const receipt = el('receipt');
  const [title, detail] = waitingMessages[order.status] || ['Order update','Check again shortly.'];
  const banner = node('div','');
  banner.className = 'waiting-banner';
  banner.append(node('h2',title),node('p',detail));
  const meter = document.createElement('progress');
  meter.max = stages.length;
  meter.value = stages.indexOf(order.status) + 1;
  meter.setAttribute('aria-label','Pickup progress');
  banner.append(meter);
  receipt.replaceChildren(banner);
  const tracking = node('ol','');
  tracking.className = 'tracking';
  tracking.setAttribute('aria-label','Order progress');
  for (const stage of stages) {
    const step = node('li',stageNames[stage]);
    if (stage === order.status) step.setAttribute('aria-current','step');
    tracking.append(step);
  }
  receipt.append(tracking,
    node('p','Order #' + order.id.slice(0,8)),
    node('p','Pickup: ' + pickupDetails(order)),
    ...itemisedSummary(order.items, order.total)
  );
  if (order.status === 'PAYMENT_FAILED') {
    receipt.append(node('p','Payment was declined or the service did not respond. Retry this saved order.'));
    const retry = button('Retry payment', async () => {
      if (retryingOrders.has(order.id)) return;
      retryingOrders.add(order.id);
      retry.disabled = true;
      retry.textContent = 'Processing payment…';
      let updated;
      try {
        updated = await api('/api/orders/'+order.id+'/retry',{method:'POST'});
      } catch(error) {
        notices(error.message);
      } finally {
        retryingOrders.delete(order.id);
        retry.disabled = false;
        retry.textContent = 'Retry payment';
      }
      if (selectedOrder === order.id) renderReceipt(updated || order);
      await history();
    });
    retry.disabled = retryingOrders.has(order.id);
    if (retry.disabled) retry.textContent = 'Processing payment…';
    receipt.append(retry);
  }

}

async function history(background = false) {
  const request = ++historyRequest;
  try {
    if (trackingPage) {
      if (!selectedOrder) {
        el('receipt').replaceChildren(node('p','Choose an order from Order history.'));
        return;
      }
      const order = await api('/api/orders/' + encodeURIComponent(selectedOrder));
      if (request !== historyRequest) return;
      const snapshot = JSON.stringify(order);
      if (!background || renderedOrders !== snapshot) renderReceipt(order);
      renderedOrders = snapshot;
      return;
    }
    const orders = await api('/api/orders');
    if (request !== historyRequest) return;
    const snapshot = JSON.stringify(orders);
    if (background && snapshot === renderedOrders) return;
    renderedOrders = snapshot;
    el('history').replaceChildren(...orders.map(order => {
      const card = orderCard(order);
      const link = node('a','Track order #' + order.id.slice(0,8));
      link.href = trackingURL(order.id);
      card.append(link);
      return card;
    }));
    if (!orders.length) el('history').append(node('p','No orders yet.'));
  } catch(error) {
    if (request !== historyRequest || (background && renderedOrders !== null)) return;
    renderedOrders = null;
    el(trackingPage ? 'receipt' : 'history').replaceChildren(node('p',error.message));
  }
}

function updatePickupField() {
  const scheduled = el('pickup-option').value === 'scheduled';
  el('pickup-time-field').hidden = !scheduled;
  el('pickup-time').required = scheduled;
}

el('pickup-option')?.addEventListener('change', updatePickupField);
el('back-to-cart')?.addEventListener('click', () => el('checkout').close());
el('checkout')?.addEventListener('cancel', event => {
  if (placing) event.preventDefault();
});
el('place')?.addEventListener('click', () => {
  const items = [...cart.values()];
  el('checkout-items').replaceChildren(...itemisedSummary(items,
    items.reduce((sum,item) => sum + item.price * item.quantity,0)));
  el('checkout-message').textContent = '';
  updatePickupField();
  el('checkout').showModal();
});

el('checkout-form')?.addEventListener('submit', async event => {
  event.preventDefault();
  if (placing || !cart.size) return;
  const pickupName = el('pickup-name').value.trim();
  const scheduled = el('pickup-option').value === 'scheduled';
  const pickupTime = new Date(el('pickup-time').value);
  const now = Date.now();
  if (!pickupName) {
    el('checkout-message').textContent = 'Enter a pickup name.';
    return;
  }
  if (scheduled && !(pickupTime.getTime() > now && pickupTime.getTime() <= now + 7*24*60*60*1000)) {
    el('checkout-message').textContent = 'Choose a future pickup time within the next 7 days.';
    return;
  }
  placing = true;
  const controls = ['pay-now','back-to-cart','pickup-name','pickup-option','pickup-time'];
  controls.forEach(id => { el(id).disabled = true; });
  el('checkout-message').textContent = 'Processing payment…';
  let order;
  try {
    const items = [...cart.values()].map(({id,quantity})=>({id,quantity}));
    const body = {items,pickup_name:pickupName,pickup_at:scheduled ? pickupTime.toISOString() : ''};
    order = await api('/api/orders',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)});
    cart.clear();
    el('checkout').close();
    location.assign(trackingURL(order.id));
  } catch(error) {
    el('checkout-message').textContent = error.message;
  } finally {
    placing = false;
    controls.forEach(id => { el(id).disabled = false; });
    renderCart();
  }
});

async function kitchen(event) {
  event?.preventDefault();
  const headers = {'Authorization':'Bearer '+el('token').value,'Content-Type':'application/json'};
  try {
    const orders = await api('/api/staff/orders',{headers});
    el('staff').replaceChildren(...orders.map(order=>{
      const card = orderCard(order);
      card.append(node('p','Pickup: ' + pickupDetails(order)));
      const next = {PAID:'PREPARING',PREPARING:'READY',READY:'COLLECTED'}[order.status];
      if (next) card.append(button('Mark '+next.toLowerCase(),async event=>{
        event.currentTarget.disabled = true;
        try {
          await api('/api/staff/orders/'+order.id,{method:'PATCH',headers,body:JSON.stringify({status:next})});
          await kitchen();
        } catch(error) { notices(error.message); await kitchen(); }
      }));
      return card;
    }));
    if (!orders.length) el('staff').append(node('p','No paid orders.'));
  } catch(error) { el('staff').replaceChildren(node('p',error.message)); }
}
el('refresh')?.addEventListener('click',() => history());
el('reload-menu')?.addEventListener('click',loadMenu);
el('staff-form')?.addEventListener('submit',kitchen);
if (el('menu')) {
  renderCart();
  loadMenu();
}
if (trackingPage || el('history')) {
  history();
  setInterval(() => { void history(true); }, 40_000);
}
