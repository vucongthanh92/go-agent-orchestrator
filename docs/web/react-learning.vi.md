# Học React qua go-agent-orchestrator

Bạn không cần học toàn bộ React trước khi bắt đầu. Mỗi bước dưới đây gắn một
khái niệm với code đang chạy, một bài tập nhỏ và cách kiểm tra. Code/identifier
vẫn dùng tiếng Anh; phần giải thích này dùng tiếng Việt để dễ trao đổi.

## 0. Chạy và nhìn thấy kết quả

Đọc [web/README.md](../../web/README.md), cài dependencies rồi chạy `npm run dev`
trong `web/`. Mở địa chỉ Vite in ra. Đây là **preview chỉ đọc**: không cần token,
PostgreSQL hay model. Các nút approval bị khóa có chủ đích.

Thử chỉnh `--accent` trong `src/styles/tokens.css`. Giao diện thay đổi ngay qua
hot reload. Đây chỉ là thay đổi hiển thị, không thay đổi quyền hay trạng thái run.

## 1. Component và JSX: nhìn UI như cây hàm

Bắt đầu từ `web/src/main.tsx`, rồi đọc `app/App.tsx` và `app/AppShell.tsx`.

- Component là một hàm trả về mô tả giao diện bằng JSX.
- `<AppShell />` là component của chúng ta; `<main>` là phần tử HTML.
- JSX trông giống HTML nhưng là cú pháp của JavaScript/TypeScript: dùng
  `className`, biểu thức trong `{...}`, và đóng các thẻ.
- `createRoot` gắn cây React vào `<div id="root">` trong `index.html`.
- `StrictMode` giúp phát hiện một số lỗi khi phát triển; đừng dựa vào việc một
  render/effect chỉ chạy một lần để thực hiện side effect quan trọng.

Cây chính:

```text
main.tsx
  AppProviders (query cache)
    BrowserRouter (URL)
      App (chọn route)
        AppShell (header, navigation, main)
          Outlet (page tương ứng URL)
```

**Bài tập:** đổi câu mô tả trong `WorkspacePage.tsx`. Xác định phần nào là JSX,
phần nào là chuỗi và phần nào là component được tái sử dụng.

## 2. Props và TypeScript: dữ liệu đi từ cha xuống con

Đọc `features/runs/WorkflowTimeline.tsx` và `features/runs/types.ts`.

`WorkflowTimeline` nhận danh sách bước qua props. `RunDetail` truyền danh sách này
xuống. `PreviewStep` mô tả các field mà component cần;
TypeScript giúp phát hiện sai tên/sai kiểu khi viết code.

**Điểm cần nhớ:** type không kiểm chứng JSON ngoài mạng và không cấp quyền.
`PreviewRun` là view model giả lập, không phải DTO mà backend đã cam kết.

**Bài tập:** thêm một mô tả ngắn vào một bước trong `features/runs/preview.ts`.
Sau đó thử truyền `stages="first"` thay vì một danh sách để quan sát typecheck báo lỗi;
hoàn tác lỗi trước khi chạy các kiểm tra cuối.

## 3. Render danh sách và trạng thái hiển thị

Đọc `.map(...)` trong `WorkflowTimeline.tsx` và `StatusBadge.tsx`.

- `.map` biến dữ liệu thành các component.
- `key={stage.id}` giúp React nhận diện phần tử ổn định khi danh sách thay đổi.
  Số thứ tự hiển thị có thể dùng index; danh tính phần tử nên dùng ID.
- `StepState` là union type, nên badge phải xử lý các giá trị đã khai báo.
- Text của badge giải thích ý nghĩa; màu sắc không phải tín hiệu duy nhất.

**Bài tập:** thay nhãn của trạng thái `queued`, kiểm tra cả nội dung và cách xuống
hàng trên màn hình nhỏ. Không tự thêm trạng thái "approved" giả cho tiện demo.

## 4. useState: state cục bộ, không phải state của server

Đọc `components/GovernanceInspector.tsx`.

`explanationOpen` chỉ quyết định đoạn giải thích có hiện hay không. Khi click,
`setExplanationOpen(open => !open)` tính trạng thái mới từ giá trị trước đó.
React render lại giao diện tương ứng; không cần dùng `querySelector` để đổi DOM.
`useId` tạo liên kết ổn định giữa button và nội dung qua `aria-controls`.

Đừng chỉnh props trực tiếp hoặc coi mutation dữ liệu là cách render. Đặc biệt,
**không tăng `state_version` hoặc mở khóa approval trong React**. Những giá trị
đó phải đến từ Go API sau khi xác thực và ghi transaction thành công.

**Bài tập:** dùng bàn phím để mở/đóng giải thích; kiểm tra `aria-expanded` trong
DevTools. Quan sát không có request approval trong Network.

## 5. Router: URL cũng là một phần của giao diện

Đọc `app/App.tsx`, `AppShell.tsx` và `pages/RunPage.tsx`.

- `Routes`/`Route` chọn page theo URL.
- `NavLink` cho navigation có trạng thái active; `Link` thay đổi URL trong app.
- `Outlet` là chỗ page con xuất hiện trong layout chung.
- `useParams` đọc `runId`; ID không tồn tại phải có giao diện not-found.
- Go cần SPA fallback để reload URL sâu vẫn tải được ứng dụng.

**Bài tập:** mở trực tiếp `/preview/runs/preview-credit-01`, rồi thử `/preview/runs/unknown`.
Đọc vì sao missing JavaScript và `/v1/...` không được trả về HTML của SPA.

## 6. Query state: loading / error / data

Đọc `features/runs/usePreviewRun.ts`, `preview.ts` và `app/AppProviders.tsx`.

`useQuery` quản lý trạng thái bất đồng bộ. `queryKey` phân biệt dữ liệu theo
nguồn và ID. Hiện tại `getPreviewRun` chỉ trả fixture qua Promise, **không gọi
HTTP**. Cách tách adapter này giúp bài sau thay bằng client API mà không viết
fetch lặp lại trong từng card.

`SampleRunPage` xử lý `isPending`, `isError`, rồi mới dùng `data`. Không dùng dữ liệu
mẫu làm fallback âm thầm khi API thật thất bại. `QueryClient` được tạo một lần
cho mỗi app qua lazy `useState`, không tạo lại cache trong mỗi render.

**Bài tập:** đọc test unknown-ID; giải thích vì sao trang đó không xuất hiện nút
approval. Việc cache dữ liệu không biến browser thành nguồn quyết định trạng thái.

## 7. CSS Modules và design tokens

`tokens.css` chứa màu/font dùng chung; `global.css` chứa nền tảng. Mỗi component
nhập CSS Module riêng; `styles.step` được build thành class có scope.

**Bài tập:** chỉnh padding của `.step` trong `features/runs/Run.module.css`, rồi
so sánh desktop/mobile. Giữ focus ring, disabled state, chữ đủ đọc và không gây
cuộn ngang. Font đã được phục vụ local để app không phụ thuộc CDN khi chạy.

## 8. useEffect chỉ khi cần đồng bộ với bên ngoài

Trong `AppShell`, effect đưa focus tới nội dung chính sau khi chuyển route.
Đây là tương tác với DOM bên ngoài render. `useRef` giữ DOM reference và pathname
trước đó mà không tạo thêm render.

Không thêm effect chỉ để tính giá trị có thể tính từ props, hay để sao chép
query data vào một state thứ hai. Với dữ liệu server, dùng query layer đã thống
nhất; với approval, dùng mutation được thiết kế riêng ở milestone sau.

## 9. Kiểm thử hành vi người dùng

Đọc `app/App.test.tsx`:

- Chọn element bằng role/tên dễ tiếp cận thay vì class CSS nội bộ.
- Click navigation và chờ nội dung bất đồng bộ xuất hiện.
- Chứng minh nút authority bị khóa và không có fetch khi dùng preview.
- Lỗi/not-found phải được nhìn thấy, không biến thành dữ liệu thành công giả.

`web/e2e/workspace.spec.ts` chạy Chromium thật trên **Go server đã embed assets**,
bao gồm reload deep link, mobile, thiếu asset/API và kiểm tra không có request
ra CDN hoặc `/v1` từ preview. Nó không dùng database/model thật.

**Bài tập:** thêm một kiểm tra hành vi cho thay đổi UI nhỏ của bạn. Đừng sửa test
chỉ để bỏ qua lỗi hoặc để cho phép approval giả.

## 10. Từ source đến Go binary

```text
.tsx / CSS / fonts -> Vite -> web/dist -> go:embed -> Go binary
```

Node chỉ cần để phát triển/build. Ordinary Go build không có tag `webassets`
vẫn hoạt động mà không cần Node hoặc dist. Khi build có tag, phải build frontend
trước. Không commit `node_modules` hoặc dist để chữa lỗi thứ tự build.

## Cách chúng ta sẽ làm các bài tiếp theo

Mỗi slice nên có: **khái niệm -> file thật -> thay đổi nhỏ -> kiểm tra -> giải
thích lại bằng lời của bạn**. Ví dụ tiếp theo là authenticated read-only run data,
sau khi thống nhất auth/client và các API còn thiếu. Approval là một slice riêng,
phải giữ version/digest/owner checks và xử lý409 bằng tải lại + review lại.

Tự kiểm tra trước khi kết thúc một bài:

1. Tôi chỉ ra được component cha, props và dữ liệu/state thuộc về ai chưa?
2. Tôi giải thích được vì sao frontend chưa có authority để đổi trạng thái run chưa?
3. Tôi đã chạy `npm run check` và kiểm tra browser cho thay đổi tương ứng chưa?
4. Tôi có vô tình đưa token vào `VITE_*`, fixture, storage hoặc log không?

Tài liệu gốc: [React Learn](https://react.dev/learn),
[Thinking in React](https://react.dev/learn/thinking-in-react),
[TypeScript với React](https://react.dev/learn/typescript).

## 11. State machine với useReducer — interactive demo

**Khái niệm:** Khi nhiều nút thay đổi cùng một workflow, `useReducer` gom quy tắc
chuyển trạng thái vào một hàm thuần. `dispatch({ type: 'advance' })` diễn tả ý định;
reducer trả về state mới, không gọi API hay thực hiện side effect.

**File thực tế:** `web/src/features/demo/model.ts` định nghĩa state/action/reducer.
`web/src/pages/DemoPage.tsx` dùng `useReducer`, controlled input cho title/project
và `useState` riêng cho checkbox xác nhận. Mỗi gate reset checkbox để người dùng
xác nhận lại; toàn bộ thao tác đều là mô phỏng, không phải approval thật.

**Bài tập:** thêm một project giả vào dropdown hoặc sửa nội dung giải thích của
một checkpoint. Sau đó thử hủy run và reset. Không biến nút demo thành API call.

**Kiểm tra:** chạy `npm run check` và `npm run test:e2e` trong `web/`. Trên
`/demo`, duyệt tuần tự các gate; sau reload phải quay về form tạo task. Đọc
`DemoPage.test.tsx` và `e2e/demo.spec.ts` để thấy test kiểm tra điều này thế nào.

Xem [hướng dẫn chạy localhost và walkthrough](local-demo.md).

## 12. Inbox thật và side effect có xác nhận

**Khái niệm:** `useState` giữ dữ liệu hiển thị, còn request mạng nằm trong effect
đọc hoặc event handler. Không dùng effect để tự tạo task. Một request chưa rõ
kết quả cần refresh đối soát; retry giữ cùng idempotency key và input đã chốt.

**File thực tế:** `web/src/pages/InboxPage.tsx` quản lý pairing, refresh và xác nhận;
`web/src/features/inbox/api.ts` gọi API cùng origin. Mã pairing nằm trong input
không controlled và bị xóa sau submit; cookie HttpOnly thuộc Go, không được đọc
bằng React hay lưu vào localStorage. Các trang preview khác vẫn độc lập.

**Bài tập:** thêm lời giải thích cho trạng thái `needs_sync`, giữ nút tạo task bị
chặn. **Kiểm tra:** `npm run check`, đọc `Inbox.test.tsx`; dùng `TEST_CASE=ui` trong
runbook để kiểm tra browser với PostgreSQL. Không đưa ví dụ học React vào UI.

## Slice #48: form có trạng thái và dữ liệu lưu ở server

Khái niệm: session cookie thuộc server, còn CSRF và trạng thái form chỉ nằm
trong bộ nhớ React. Xem `web/src/pages/LoginPage.tsx`,
`web/src/pages/WorkspacePage.tsx` và `web/src/features/onboarding/`.
`CreateResource` giữ nguyên input/request key khi chưa xác nhận được kết quả;
`RepositoryLink` chỉ gửi liên kết sau khi user xác nhận. Không lưu token vào
localStorage và không đưa nội dung học React vào UI sản phẩm.

Bài tập tùy chọn: đọc test retry cùng request key, thay fixture tên organization
và kiểm tra dữ liệu vẫn được escape. Xác minh bằng `npm run check` trong `web/`
và luồng offline `TEST_CASE=github-ui` ở runbook GitHub login.

## Slice #50: route thật và route tương thích

Từ issue #112, Workspace Management nằm ở `/workspace` (trước đó là `/`); `/onboarding` dùng `Navigate` với
`replace` để bookmark và callback cũ tiếp tục hoạt động. Component thực tế là
`WorkspacePage.tsx`; dữ liệu vẫn đến từ API đã có. `navigation.ts`
giữ một mục Workspace, còn preview có URL `/preview` riêng.

Bài tập tùy chọn: mở bookmark `/onboarding`, kiểm tra URL chuyển về `/workspace`, menu
Workspace active và reload vẫn đúng màn hình. Xác minh bằng test route trong
`App.test.tsx` và Playwright `workspace.spec.ts`; không cần thêm nội dung học vào UI.

## Slice #52A: form sửa tên với version và retry

`features/onboarding/EditName.tsx` giữ draft trong state, còn `useRef` giữ request
key/input đã gửi để retry đúng cùng một ý định. `name_version` thuộc server;
version lúc mở form được chụp lại, không tự thay bằng version mới khi có xung đột.
Sau HTTP 409, người dùng phải refresh và xem lại tên trước khi sửa tiếp.

Bài tập tùy chọn: đọc `EditName.test.tsx`, mô phỏng 503 lần đầu rồi 200, kiểm tra
hai request có cùng body/key; mô phỏng refresh lỗi sau Save thành công để thấy
không có PATCH thứ hai. Xác minh bằng `npm run check` và luồng hai tab trong
`e2e/onboarding-live.spec.ts`. Không thêm nội dung học vào giao diện sản phẩm.

## Slice #52B: lifecycle có bước kiểm tra trước khi xác nhận

`LifecycleControl.tsx` tải trạng thái/blocker từ server trước khi cho xác nhận.
Draft xác nhận, trạng thái busy và request key là ba phần khác nhau; lỗi 409
yêu cầu kiểm tra lại, còn phản hồi không rõ giữ nguyên intent để retry.
`ProjectHistory.tsx` chỉ GET dữ liệu giữ lại, không cấp quyền chạy/hủy model.

Bài tập tùy chọn: đọc `LifecycleControl.test.tsx`, thay fixture thành runtime
chưa dừng và kiểm tra POST không được gửi; mô phỏng refresh lỗi sau xác nhận
để chứng minh không có mutation lần hai. Xác minh bằng `npm run check` và
Playwright lifecycle flow. Không đưa phần học React vào UI sản phẩm.

## Tạo task thủ công trong Workspace

Form giữ payload và idempotency key trong một ref khi kết quả gửi chưa chắc chắn.
Mở [CreateManualTask.tsx](../../web/src/features/onboarding/CreateManualTask.tsx)
để xem vì sao lần retry dùng lại cùng dữ liệu. Trên project đã liên kết, thử nhập
SHA từ nhánh đích và một SHA ngoài nhánh. Kiểm tra thông báo biên nhận hoặc lỗi
ngay trong form. Test onboarding offline kiểm tra luồng tạo task trên Desktop
và Mobile bằng GitHub fixture.

### Quyền đọc repo theo project

- Khái niệm → `useState` giữ lựa chọn kết nối và ID đang nhập. `useRef` giữ
  nguyên payload và khóa idempotency nếu lần gửi cần thử lại.
- File → `web/src/features/onboarding/RepositoryLink.tsx`.
- Bài tập → chuyển giữa repo public và GitHub read app, rồi thử xác nhận khi
  còn thiếu một ID.
- Kiểm tra → nút gửi chỉ bật khi dữ liệu hợp lệ và bạn đã xác nhận. Request
  của chế độ read app chỉ thêm ID cài đặt GitHub App.

### Xác minh quyền publish trong Workspace

- Khái niệm → component nhận project qua props, giữ ID nhập và xác nhận trong
  state, rồi gửi mutation để API kiểm tra và lưu quyền.
- File → `web/src/features/onboarding/PublishGrant.tsx`.
- Bài tập → nhập một ID hợp lệ rồi quan sát nút gửi trước và sau khi xác nhận.
- Kiểm tra → nút chỉ bật khi đủ dữ liệu và xác nhận. Sau khi lưu, Workspace đọc
  lại trạng thái của project từ API.

### Trạng thái nguồn task theo project

- Khái niệm → `useEffect` tải dữ liệu theo project. Sau mutation, component
  đọc lại trạng thái từ API để hiển thị kết quả đã lưu.
- File → `web/src/features/onboarding/TaskSources.tsx`.
- Bài tập → mở hai project và so sánh kết quả sau khi kết nối một nguồn.
- Kiểm tra → nguồn đã lưu chỉ hiện ở project tương ứng. Sau một lần kiểm tra
  không thành công, trạng thái chuyển sang **Unavailable** và giờ kiểm tra đổi.

### Đồng bộ nguồn và cập nhật trạng thái

- Khái niệm → nút gửi một yêu cầu vào hàng đợi. Polling đọc lại trạng thái đã
  lưu để phát hiện lần đồng bộ đã hoàn tất hay đang chờ thử lại.
- File → `web/src/features/onboarding/TaskSources.tsx`.
- Bài tập → bấm **Sync GitHub Issues now** rồi bật/tắt lịch Jira.
- Kiểm tra → nút đồng bộ báo đang chờ, lịch theo từng nguồn và trạng thái được
  lấy lại từ API khi đổi project.

### Form nhiều trường và cấu hình thực thi

- Khái niệm → controlled form giữ mọi trường trong một state. Khi người dùng sửa
  nội dung, component bỏ dấu xác nhận cũ để họ phải duyệt lại bản mới.
- File → `web/src/features/onboarding/ExecutionProfile.tsx`.
- Bài tập → nhập `.github` vào **Allowed paths**, lưu và đọc lý do bị từ chối. Sau
  đó đổi thành `internal`, xác nhận rồi lưu lại.
- Kiểm tra → server mới là nơi quyết định hợp lệ hay không. Sau khi lưu, revision
  tăng lên. Lưu lại cùng nội dung thì revision giữ nguyên.

### Ghim image của verifier

- Khái niệm → trường nhập thuộc form cấu hình đã duyệt và được lưu theo phiên bản.
- File → `web/src/features/onboarding/ExecutionProfile.tsx`.
- Bài tập → nhập ID image có dạng `sha256:` rồi xác nhận lưu cấu hình.
- Kiểm tra → tải lại Workspace và so sánh giá trị với ID đã lưu.

## Issue #107: giao diện dashboard

### Slice A: token, khung trang và tab

- Khái niệm → token là biến CSS dùng chung cho cả app. Đổi một biến thì mọi
  component dùng biến đó đổi theo. Tab đã mở vẫn được giữ trong cây React và chỉ
  bị ẩn, nên nội dung form đang nhập không mất khi bạn chuyển tab.
- File → `web/src/styles/tokens.css`, `web/src/app/AppShell.tsx`,
  `web/src/components/Tabs.tsx`.
- Bài tập → đổi `--accent` sang màu khác, xem nút và menu, rồi hoàn tác. Sau đó mở
  **Workspace → Connections**, nhập dở một ID, sang tab **Members** rồi quay lại.
- Kiểm tra → tên đang nhập vẫn còn. Chạy `npm test` và `npm run test:e2e`.

### Slice B: từ dữ liệu API đến một dòng trong bảng

- Khái niệm → hàm thuần đổi trạng thái của server thành nhãn, màu và việc cần
  làm. Component chỉ hiển thị kết quả, không tự đoán trạng thái. TanStack Query
  dùng `queryKey` có ID project để không trộn dữ liệu giữa hai project.
- File → `web/src/features/records/states.ts` (hàm `runView`),
  `useProjectRecords.ts`, `RecordTables.tsx`.
- Bài tập → trong `Records.test.tsx`, đọc test về yêu cầu hủy. Giải thích vì sao
  nhãn là **Cancel requested** mà chưa phải **Cancelled**.
- Kiểm tra → chạy `npm test -- Records`. Một trạng thái lạ phải hiện nguyên tên
  và được xếp vào nhóm chưa biết, không được coi là thành công.

### Slice C: màn hình khi API chưa có

- Khái niệm → "không có dữ liệu" khác với "bằng 0". Trang chỉ hiện số liệu khi API
  trả về số liệu đó; phần còn thiếu phải nói rõ là chưa có.
- File → `web/src/pages/ProvidersPage.tsx`, `web/src/pages/UsagePage.tsx`.
- Bài tập → mở `/usage` và `/preview/usage`, rồi so sánh. Trang nào dùng fixture và
  dấu hiệu nào trên màn hình cho biết điều đó?
- Kiểm tra → trong tab Network, `/preview/usage` không gửi yêu cầu nào tới `/v1`.

## Issue #112: điều hướng v2

### Slice A: URL là một phần của state

- Khái niệm → project đang xem và tab đang mở nằm trong URL (`?manage=`, `?tab=`)
  thay vì trong `useState`. Nhờ vậy tải lại trang, bookmark và nút Back vẫn đúng.
- File → `web/src/pages/WorkspacePage.tsx`, `web/src/app/movedLinks.ts`.
- Bài tập → mở `/workspace?tab=policies`, tải lại trang. Sau đó mở link cũ
  `/settings?section=execution` và xem URL đổi thành gì.
- Kiểm tra → cả hai cách đều mở tab **Policies**. Đọc test về link cũ trong
  `App.test.tsx`.

### Slice B: chia trang lớn thành component nhỏ

- Khái niệm → trang chỉ chọn component cần hiện. Mỗi panel nhận dữ liệu qua props
  và lo một việc, nên bạn sửa một panel mà không phải đọc cả trang.
- File → `web/src/features/onboarding/OrganizationTree.tsx`, `ProjectPanel.tsx`,
  `ProjectOverview.tsx`.
- Bài tập → bấm tên project, rồi bấm **Manage** của project khác. Tìm trong
  `OrganizationTree.tsx` đoạn xử lý từng nút.
- Kiểm tra → tên project đổi project đang làm việc và mở Tasks. **Manage** chỉ mở
  phần quản lý, không đổi **Active project**.

### Slice C: chưa biết khác với bằng 0

- Khái niệm → `undefined` nghĩa là chưa có câu trả lời từ API. Nếu đổi nó thành 0,
  người dùng sẽ tưởng không còn việc cần làm.
- File → `web/src/lib/count.ts`, `web/src/components/Metrics.tsx`,
  `web/src/app/NavBadge.tsx`.
- Bài tập → tắt API rồi mở **Tasks**. Giải thích vì sao menu không hiện số.
- Kiểm tra → chạy `npm test`. Ô số liệu chỉ hiện số khi dữ liệu đã tải.

### Slice D: Ticket, Task và Run

- Khái niệm → Ticket là yêu cầu từ GitHub hoặc Jira. Task là việc nội bộ. Run là
  một lần thử làm Task. Đặt tên đúng giúp bạn biết component đang đọc loại nào.
- File → `web/src/features/inbox/TicketList.tsx`,
  `web/src/features/records/RecordTables.tsx`.
- Bài tập → mở một task có hai run và tìm số thứ tự của từng lần thử.
- Kiểm tra → **Plan ticket** bị khóa vì server chưa tách được Ticket thành nhiều
  Task. Màn hình `/preview/review` chỉ là dữ liệu mẫu.
