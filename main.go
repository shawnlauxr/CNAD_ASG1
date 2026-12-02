package main

import (
 "context"
 "crypto/rand"
 "crypto/subtle"
 "database/sql"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 mathrand "math/rand/v2"
 "mime"
 "net/http"
 "net/http/httputil"
 "net/url"
 "os"
 "strconv"
 "strings"
 "time"
 "unicode"
 "unicode/utf8"

 _ "modernc.org/sqlite"
)

type Item struct { ID int `json:"id"`; Name string `json:"name"`; Description string `json:"description"`; Price int `json:"price"` }
type Line struct { ID int `json:"id"`; Quantity int `json:"quantity"`; Name string `json:"name"`; Price int `json:"price"` }
type Order struct {
 ID string `json:"id"`
 Created string `json:"created"`
 Status string `json:"status"`
 Total int `json:"total"`
 Items []Line `json:"items"`
 PickupName string `json:"pickup_name"`
 PickupAt string `json:"pickup_at"`
}
type App struct { db *sql.DB; client *http.Client; menuURL, paymentURL, staffToken string }

func env(key, fallback string) string {
 if value := os.Getenv(key); value != "" { return value }
 return fallback
}

func respond(w http.ResponseWriter, status int, value any) {
 w.Header().Set("Content-Type", "application/json")
 w.Header().Set("Cache-Control", "no-store")
 w.WriteHeader(status)
 if err := json.NewEncoder(w).Encode(value); err != nil { log.Print(err) }
}

func fail(w http.ResponseWriter, status int, message string) { respond(w, status, map[string]string{"error":message}) }

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
 media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
 if media != "application/json" { fail(w,415,"Send application/json"); return false }
 decoder := json.NewDecoder(http.MaxBytesReader(w,r.Body,8192))
 decoder.DisallowUnknownFields()
 if err := decoder.Decode(v); err != nil || decoder.Decode(new(any)) != io.EOF {
  fail(w,400,"Invalid JSON request")
  return false
 }
 return true
}

func newID() string {
 var value [24]byte
 if _, err := rand.Read(value[:]); err != nil { panic(err) }
 return hex.EncodeToString(value[:])
}

func openDB(role string) *sql.DB {
 db, err := sql.Open("sqlite", env("DB_FILE","/data/"+role+".db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
 if err != nil { log.Fatal(err) }
 db.SetMaxOpenConns(1)
 var schema string
 switch role {
 case "menu":
  schema = `CREATE TABLE IF NOT EXISTS menu(id INTEGER PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL, price INTEGER NOT NULL CHECK(price>0));
INSERT OR IGNORE INTO menu VALUES
 (1,'Chicken Rice Bowl','Ginger rice, roast chicken and cucumber',690),
 (2,'Mushroom Toast','Sourdough, mushrooms and black pepper',590),
 (3,'Iced Kopi','Singapore-style coffee over ice',280),
 (4,'Pandan Cake','A slice of soft pandan chiffon',350);`
 case "order":
  schema = `CREATE TABLE IF NOT EXISTS orders(id TEXT PRIMARY KEY, customer TEXT NOT NULL, created TEXT NOT NULL, status TEXT NOT NULL, total INTEGER NOT NULL, items TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS orders_customer ON orders(customer,created);`
 }
 if _,err = db.Exec(schema); err != nil { log.Fatal(err) }
 if role == "order" {
  if err := migratePickup(db); err != nil { log.Fatal(err) }
 }
 return db
}

func migratePickup(db *sql.DB) error {
 tx, err := db.Begin()
 if err != nil { return err }
 defer tx.Rollback()
 var version int
 if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil { return err }
 if version == 0 {
  for _, statement := range []string{
   "ALTER TABLE orders ADD COLUMN pickup_name TEXT NOT NULL DEFAULT ''",
   "ALTER TABLE orders ADD COLUMN pickup_at TEXT NOT NULL DEFAULT ''",
   "PRAGMA user_version = 1",
  } {
   if _, err := tx.Exec(statement); err != nil { return err }
  }
 }
 return tx.Commit()
}

func (a App) menu(w http.ResponseWriter,r *http.Request) {
 rows,err:=a.db.QueryContext(r.Context(),"SELECT id,name,description,price FROM menu ORDER BY id")
 if err!=nil { fail(w,500,"Menu storage unavailable");return }
 defer rows.Close()
 items:=[]Item{}
 for rows.Next(){
  var item Item
  if err=rows.Scan(&item.ID,&item.Name,&item.Description,&item.Price);err!=nil {fail(w,500,"Cannot read menu");return}
  items=append(items,item)
 }
 if rows.Err()!=nil {fail(w,500,"Cannot read menu");return}
 respond(w,200,items)
}

func(a App) upsertMenu(w http.ResponseWriter,r *http.Request){
 if !a.authorized(r){fail(w,401,"Valid staff token required");return}
 var item Item
 if !readJSON(w,r,&item){return}
 item.Name=strings.TrimSpace(item.Name)
 item.Description=strings.TrimSpace(item.Description)
 if item.ID<1||item.ID>10000||len(item.Name)<1||len(item.Name)>80||len(item.Description)>250||item.Price<1||item.Price>100000{
  fail(w,400,"Use ID 1–10000, a name, description up to 250 bytes and price 1–100000 cents");return
 }
 _,err:=a.db.ExecContext(r.Context(),`INSERT INTO menu (id,name,description,price) VALUES (?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET name=excluded.name,description=excluded.description,price=excluded.price`,item.ID,item.Name,item.Description,item.Price)
 if err!=nil{fail(w,500,"Cannot save menu item");return}
 respond(w,200,item)
}

func customer(r *http.Request) string {
 cookie,err:=r.Cookie("cafe_session")
 if err!=nil || len(cookie.Value)!=48{return ""}
 if _,err=hex.DecodeString(cookie.Value);err!=nil{return ""}
 return cookie.Value
}

func (a App) create(w http.ResponseWriter,r *http.Request) {
 session:=customer(r)
 if session=="" {fail(w,401,"Open the home page to start a session");return}
 var request struct {
  Items []struct {
   ID int `json:"id"`
   Quantity int `json:"quantity"`
  } `json:"items"`
  PickupName *string `json:"pickup_name"`
  PickupAt string `json:"pickup_at"`
 }
 if !readJSON(w,r,&request){return}
 pickupName := ""
 if request.PickupName != nil {
  pickupName = strings.TrimSpace(*request.PickupName)
  if pickupName == "" || utf8.RuneCountInString(pickupName) > 60 || strings.IndexFunc(pickupName, unicode.IsControl) >= 0 {
   fail(w, 400, "Enter a pickup name of 1 to 60 characters")
   return
  }
 }
 pickupAt := ""
 if request.PickupAt != "" {
  at, err := time.Parse(time.RFC3339, request.PickupAt)
  now := time.Now()
  if pickupName == "" || err != nil || !at.After(now) || at.After(now.Add(7*24*time.Hour)) {
   fail(w, 400, "Choose a pickup time in the next 7 days and enter a pickup name")
   return
  }
  pickupAt = at.UTC().Format(time.RFC3339)
 }
 if len(request.Items)==0||len(request.Items)>20 {fail(w,400,"Choose between 1 and 20 menu items");return}
 req,err:=http.NewRequestWithContext(r.Context(),http.MethodGet,a.menuURL+"/api/menu",nil)
 if err!=nil {fail(w,503,"Menu temporarily unavailable");return}
 res,err:=a.client.Do(req)
 if err!=nil {fail(w,503,"Menu temporarily unavailable");return}
 defer res.Body.Close()
 var menu []Item
 if res.StatusCode!=200 || json.NewDecoder(io.LimitReader(res.Body,65536)).Decode(&menu)!=nil {fail(w,503,"Menu temporarily unavailable");return}
 items:=make(map[int]Item)
 for _,item:=range menu{items[item.ID]=item}
 order:=Order{ID:newID(),Created:time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z"),Status:"PAYMENT_FAILED",PickupName:pickupName,PickupAt:pickupAt}
 seen:=map[int]bool{}
 for _,line:=range request.Items{
  item,ok:=items[line.ID]
  if !ok||seen[line.ID]||line.Quantity<1||line.Quantity>10 {fail(w,400,"Use a valid menu item once, with quantity 1 to 10");return}
  seen[line.ID]=true
  order.Items=append(order.Items,Line{line.ID,line.Quantity,item.Name,item.Price})
  order.Total+=item.Price*line.Quantity
 }
 encoded,err:=json.Marshal(order.Items)
 if err!=nil {fail(w,500,"Cannot encode order");return}
 if _,err=a.db.ExecContext(r.Context(),"INSERT INTO orders(id,customer,created,status,total,items,pickup_name,pickup_at) VALUES(?,?,?,?,?,?,?,?)",order.ID,session,order.Created,order.Status,order.Total,string(encoded),order.PickupName,order.PickupAt);err!=nil{fail(w,500,"Cannot save order");return}
 a.attemptPayment(w,r,order,201)
}

func (a App) attemptPayment(w http.ResponseWriter,r *http.Request,o Order,status int) {
 result,err:=a.db.ExecContext(r.Context(),"UPDATE orders SET status='PAYMENT_PENDING' WHERE id=? AND status='PAYMENT_FAILED'",o.ID)
 if err!=nil {fail(w,500,"Cannot start payment");return}
 changed,_:=result.RowsAffected()
 if changed!=1 {fail(w,409,"Order cannot be paid again");return}
 next:="PAYMENT_FAILED"
 payload:=fmt.Sprintf("{\"amount\":%d}",o.Total)
 req,err:=http.NewRequestWithContext(r.Context(),http.MethodPost,a.paymentURL+"/charge",strings.NewReader(payload))
 if err==nil {
  req.Header.Set("Content-Type","application/json")
  if res,err:=a.client.Do(req);err==nil{
   defer res.Body.Close()
   var response struct{Approved bool `json:"approved"`}
   if res.StatusCode==200 && json.NewDecoder(io.LimitReader(res.Body,4096)).Decode(&response)==nil && response.Approved{next="PAID"}
  }
 }
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
 defer cancel()
 if _,err=a.db.ExecContext(ctx,"UPDATE orders SET status=? WHERE id=?",next,o.ID);err!=nil{fail(w,500,"Cannot save payment result");return}
 o.Status=next
 respond(w,status,o)
}

func scanOrder(row interface{ Scan(...any) error })(Order,error){
 var o Order
 var items string
 err := row.Scan(&o.ID, &o.Created, &o.Status, &o.Total, &items, &o.PickupName, &o.PickupAt)
 if err==nil{err=json.Unmarshal([]byte(items),&o.Items)}
 return o,err
}

const orderFields="SELECT id,created,status,total,items,pickup_name,pickup_at FROM orders"

func(a App)orderDetails(w http.ResponseWriter,r *http.Request){
 session:=customer(r)
 if session==""{fail(w,401,"Open the menu to start an ordering session");return}
 order,err:=scanOrder(a.db.QueryRowContext(r.Context(),orderFields+" WHERE id=? AND customer=?",r.PathValue("id"),session))
 if errors.Is(err,sql.ErrNoRows){fail(w,404,"Order not found in this browser session");return}
 if err!=nil{fail(w,500,"Cannot load order");return}
 respond(w,200,order)
}

func(a App)retry(w http.ResponseWriter,r *http.Request){
 session:=customer(r)
 if session==""{fail(w,401,"Session required");return}
 o,err:=scanOrder(a.db.QueryRowContext(r.Context(),orderFields+" WHERE id=? AND customer=?",r.PathValue("id"),session))
 if errors.Is(err,sql.ErrNoRows){fail(w,404,"Order not found");return}
 if err!=nil{fail(w,500,"Cannot load order");return}
 a.attemptPayment(w,r,o,200)
}

func(a App)authorized(r *http.Request)bool{
 return a.staffToken!="" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")),[]byte("Bearer "+a.staffToken))==1
}

func(a App)history(w http.ResponseWriter,r *http.Request,staff bool){
 query:=orderFields
 args:=[]any{}
 if staff {
  if !a.authorized(r){fail(w,401,"Valid staff token required");return}
  query+=" WHERE status IN ('PAID','PREPARING','READY','COLLECTED')"
 }else{
  session:=customer(r)
  if session==""{fail(w,401,"Session required");return}
  query+=" WHERE customer=?"
  args=append(args,session)
 }
 rows,err:=a.db.QueryContext(r.Context(),query+" ORDER BY created DESC LIMIT 100",args...)
 if err!=nil{fail(w,500,"Cannot load orders");return}
 defer rows.Close()
 orders:=[]Order{}
 for rows.Next(){
  o,err:=scanOrder(rows)
  if err!=nil{fail(w,500,"Cannot read order");return}
  orders=append(orders,o)
 }
 if rows.Err()!=nil{fail(w,500,"Cannot read orders");return}
 respond(w,200,orders)
}

func(a App)update(w http.ResponseWriter,r *http.Request){
 if !a.authorized(r){fail(w,401,"Valid staff token required");return}
 var v struct{Status string `json:"status"`}
 if !readJSON(w,r,&v){return}
 prev,ok:=map[string]string{"PREPARING":"PAID","READY":"PREPARING","COLLECTED":"READY"}[v.Status]
 if !ok{fail(w,400,"Invalid kitchen status");return}
 result,err:=a.db.ExecContext(r.Context(),"UPDATE orders SET status=? WHERE id=? AND status=?",v.Status,r.PathValue("id"),prev)
 if err!=nil{fail(w,500,"Cannot update order");return}
 n,_:=result.RowsAffected()
 if n!=1{fail(w,409,"Order status changed or transition is invalid");return}
 respond(w,200,v)
}

func proxy(raw string)*httputil.ReverseProxy{
 target,err:=url.Parse(raw)
 if err!=nil || target.Host==""{log.Fatal("invalid upstream: ",raw)}
 p:=httputil.NewSingleHostReverseProxy(target)
 p.Transport=&http.Transport{ResponseHeaderTimeout:8*time.Second}
 p.ErrorHandler=func(w http.ResponseWriter,r *http.Request,err error){fail(w,503,"Service temporarily unavailable")}
 return p
}

func main(){
 role:=env("ROLE","frontend")
 m:=http.NewServeMux()
 a:=App{client:&http.Client{Timeout:2*time.Second},menuURL:env("MENU_URL","http://menu:8080"),paymentURL:env("PAYMENT_URL","http://payment:8080"),staffToken:os.Getenv("STAFF_TOKEN")}
 if role=="order"||role=="menu"{a.db=openDB(role);defer a.db.Close()}
 m.HandleFunc("GET /health",func(w http.ResponseWriter,r *http.Request){
  if a.db!=nil && a.db.PingContext(r.Context())!=nil {fail(w,503,"Database unavailable");return}
  respond(w,200,map[string]string{"status":"ok"})
 })
 switch role{
 case "menu":
  m.HandleFunc("GET /api/menu",a.menu)
  m.HandleFunc("PUT /api/staff/menu",a.upsertMenu)
 case "order":
  if len(a.staffToken)<16 {log.Fatal("STAFF_TOKEN must have at least 16 characters")}
  if _,err:=a.db.Exec("UPDATE orders SET status='PAYMENT_FAILED' WHERE status='PAYMENT_PENDING'");err!=nil{log.Fatal(err)}
  m.HandleFunc("POST /api/orders",a.create)
  m.HandleFunc("GET /api/orders/{id}",a.orderDetails)
  m.HandleFunc("POST /api/orders/{id}/retry",a.retry)
  m.HandleFunc("GET /api/orders",func(w http.ResponseWriter,r *http.Request){a.history(w,r,false)})
  m.HandleFunc("GET /api/staff/orders",func(w http.ResponseWriter,r *http.Request){a.history(w,r,true)})
  m.HandleFunc("PATCH /api/staff/orders/{id}",a.update)
 case "payment":
  probability,err:=strconv.ParseFloat(env("PAYMENT_SUCCESS_RATE","0.80"),64)
  if err!=nil||!(probability>=0&&probability<=1){log.Fatal("PAYMENT_SUCCESS_RATE must be between 0 and 1")}
  m.HandleFunc("POST /charge",func(w http.ResponseWriter,r *http.Request){
   var body struct{Amount int `json:"amount"`}
   if !readJSON(w,r,&body){return}
   if body.Amount<=0 {fail(w,400,"Amount must be positive");return}
   respond(w,200,map[string]bool{"approved":mathrand.Float64()<probability})
  })
 case "frontend":
  menu:=proxy(a.menuURL)
  orders:=proxy(env("ORDER_URL","http://order:8080"))
  m.Handle("/api/menu",menu)
  m.Handle("/api/staff/menu",menu)
  m.Handle("/api/orders",orders)
  m.Handle("/api/orders/",orders)
  m.Handle("/api/staff/",orders)
  m.HandleFunc("GET /{$}",func(w http.ResponseWriter,r *http.Request){
   if customer(r)==""{
    http.SetCookie(w,&http.Cookie{Name:"cafe_session",Value:newID(),Path:"/",HttpOnly:true,SameSite:http.SameSiteStrictMode,Secure:env("COOKIE_SECURE","false")=="true",MaxAge:2592000})
   }
   w.Header().Set("Cache-Control","no-cache")
   http.ServeFile(w,r,"web/index.html")
  })
  m.HandleFunc("GET /staff",func(w http.ResponseWriter,r *http.Request){
   w.Header().Set("Cache-Control","no-cache")
   http.ServeFile(w,r,"web/staff.html")
  })
  m.HandleFunc("GET /track",func(w http.ResponseWriter,r *http.Request){
   w.Header().Set("Cache-Control","no-cache")
   http.ServeFile(w,r,"web/track.html")
  })
  m.Handle("GET /assets/",http.StripPrefix("/assets/",http.FileServer(http.Dir("web/assets"))))
 default: log.Fatal("invalid role: ",role)
 }
 server:=&http.Server{Addr:":"+env("PORT","8080"),ReadHeaderTimeout:5*time.Second,ReadTimeout:10*time.Second,WriteTimeout:15*time.Second,IdleTimeout:60*time.Second,Handler:http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("X-Content-Type-Options","nosniff")
  w.Header().Set("Content-Security-Policy","default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
  m.ServeHTTP(w,r)
 })}
 log.Printf("%s listening on %s",role,server.Addr)
 log.Fatal(server.ListenAndServe())
}
