# プロパティと実行
<!-- summary: 実行のオプションとフラグと環境変数、Assumeと破棄、SetupとCleanup、Conjunction、Deadline、OnFail、Recover、NoPanic、MaxFailuresとSignatureによる1回の実行での複数の失敗、CheckFailsによる失敗の期待、シードと保存されたケースの再生と陳腐化、探索の時間予算、JSONの実行報告、Tycheが読むOpenPBTStatsの観測記録とTycheでの表示。 -->

実行の形を決める要素を扱います。
ケースの数、サイズ、破棄したケースの扱い、ケースの前後に動くもの、プロパティの組み合わせ、失敗の再現です。

## オプションとフラグ

ほとんどの設定に、`go test` の実行全体に有効なフラグと、1回の `Check` に有効なオプションがあります。
そのうち10個の設定には[環境変数](#環境変数)もあり、モジュールのすべてのパッケージに設定を与えます。
オプションがフラグより優先され、フラグが環境変数より優先されます。
ただしヘルスチェックは例外で、フラグとオプションの指定が足し合わされます。

| フラグ | オプション | デフォルト | 意味 |
| --- | --- | --- | --- |
| `-pbt.checks` | `Checks(n)` | 100 | 必要な通過ケース数 |
| `-pbt.seed` | `Seed(s)` | ランダム | 実行のシード。すべての報告に表示 |
| `-pbt.startsize`、`-pbt.maxsize` | `Sizes(start, max)` | 1、42 | 最初のケースのサイズと、増加の上限 |
| `-pbt.budget` | `Budget(d)` | 0（無制限） | 探索に使える経過時間。再実行と縮小は含まない |
| `-pbt.shrinktime` | `ShrinkTime(d)` | 30s | 失敗1件の縮小に使う時間。`go test -timeout` の期限が近いと、縮小はそれより早く終わる |
| `-pbt.failures` | `MaxFailures(n)` | 1 | 集めて縮小し報告する、種類の異なる失敗の数 |
| `-pbt.causality` | `Causality(n)` | 0（無効） | 逐次のプログラムで原因の候補を探すときの、接頭辞ごとの継続の数（5章） |
| `-pbt.coverage` | `CoverageGuided()` | false | 実行中のブロック単位のカバレッジで探索を導く（8章） |
| `-pbt.json` | `ReportJSON(path)` | 空（無効） | 実行ごとに1行のJSONの報告を追記する |
| `-pbt.observe` | `Observations(dir)` | 空（無効） | OpenPBTStatsの記録をテストごとに1ファイルへ追記する |
| `-pbt.searchsteps` | `SearchSteps(n)` | 1000 | 標的型探索のケース数 |
| `-pbt.nosave` | `NoSave()` | false | 失敗したケースを保存しない |
| `-pbt.replay` | `ReplayFile(path)` | なし | 探索の前に再実行する保存済みケース |
| `-pbt.v` | `Verbose()` | false | 開始時の再現用コマンド、通過した実行の要約、採用した縮小の各ステップをログに出す |
| | `TestdataDir(dir)` | `testdata/pbt` | 失敗したケースの保存先 |
| | `NoReplay()` | false | 保存済みケースを再実行しない |
| | `Setup(f)` | なし | 各ケースの前に `f` を実行 |
| | `CheckCoverage()` | false | 不足か未決の `Cover` 要求で失敗 |
| `-pbt.warnhealth` | `WarnHealth(checks...)` | なし | オプションのヘルスチェックを警告として有効にする。今は `HealthDuplicate` だけ |
| `-pbt.checkhealth` | `CheckHealth(checks...)` | なし | 通過した実行を失敗にするヘルスチェック（2章） |
| `-pbt.ignorehealth` | `IgnoreHealth(checks...)` | なし | 隠すヘルスチェック |
| | `ReportLimit(chars)`、`ReportDepth(levels)` | 2000、3 | 報告する値の文字数と、入れ子の値の深さ |

<!-- snippet: properties_test.go#options -->

`MakeCheck` はプロパティを `func(*testing.T)` に包みます。
プロパティの表やサブテストに向いています。

`go test` は、起動するすべてのテストバイナリに `-pbt.*` のフラグを渡します。
テストバイナリは、直接または依存先を通じてpbtをリンクしていれば、このフラグを受け付けます。
pbtをリンクしないテストバイナリは、`flag provided but not defined` というエラーで終了します。
そのため、モジュールにpbtをリンクしないテストバイナリが1つでもあれば、pbtを使うパッケージのテストが通っても `go test ./... -pbt.checks=1000` は失敗します。
モジュール全体に設定を与えるには、環境変数を使います。
`PBT_CHECKS=1000 go test ./...` は、`-pbt.checks=1000` が1つのパッケージに与える設定を、すべてのテストバイナリに与えます。
pbtをリンクしないテストバイナリは、この変数を読みません。
フラグを使う場合は、カレントディレクトリのパッケージを走らせるか、テストバイナリがpbtをリンクするパッケージを指定してください。
パッケージは最初の `-pbt.*` のフラグより前に書きます。
`go test` は、このフラグより後ろのパスをテストバイナリの引数として扱うからです。
[12章](12-agents.md#通過したままの変更を確かめる)では、`go list` でこうしたパッケージを列挙し、1つずつ走らせています。
パッケージごとのレポートを `-pbt.json` で書くためで、このフラグには環境変数がありません。

### 環境変数

pbtは10個の環境変数を読みます。
変数の名前は、フラグの名前を大文字にしたものです。
`-pbt.<name>` に `PBT_<NAME>` が対応します。

| 変数 | フラグ | 値 |
| --- | --- | --- |
| `PBT_CHECKS` | `-pbt.checks` | 整数 |
| `PBT_SEED` | `-pbt.seed` | 符号なし整数。`0` はフラグと同じくランダムなシードを選ぶ |
| `PBT_BUDGET` | `-pbt.budget` | 時間 |
| `PBT_STARTSIZE` | `-pbt.startsize` | 整数 |
| `PBT_MAXSIZE` | `-pbt.maxsize` | 整数 |
| `PBT_SEARCHSTEPS` | `-pbt.searchsteps` | 整数 |
| `PBT_SHRINKTIME` | `-pbt.shrinktime` | 時間 |
| `PBT_FAILURES` | `-pbt.failures` | 整数 |
| `PBT_NOSAVE` | `-pbt.nosave` | 真偽値 |
| `PBT_V` | `-pbt.v` | 真偽値 |

```text
PBT_CHECKS=1000 go test ./...                # すべてのパッケージに同じケース数を設定する
PBT_SEED=0x1c3 PBT_NOSAVE=true go test ./... # モジュール全体で同じシードを使う
```

変数の値の書き方はフラグと同じなので、`PBT_SEED=0x1c3`、`PBT_BUDGET=1m30s`、`PBT_NOSAVE=true` はどれも有効です。
設定されていない変数と、値が空の変数は効果を持ちません。
名前が `PBT_` で始まるほかの変数を、pbtは無視します。
ほかのフラグには変数がありません。
`-pbt.replay`、`-pbt.json`、`-pbt.observe`、`-pbt.coverage`、`-pbt.causality` と、ヘルスチェックの3つのフラグです。

設定の値は、テストコードのオプション、コマンドラインのフラグ、変数、デフォルトの順に探し、最初に見つかったものを使います。
コマンドラインのフラグは、値がデフォルトと同じでも変数より優先されます。
`PBT_CHECKS=1000 go test -pbt.checks=100` では、設定の値は100です。
`go test -args -help` は、テストバイナリのフラグを組み込みのデフォルトとともに表示します。
このヘルプに変数は出ません。

pbtが解釈できない値があると、`Check`、`CheckFails`、`CheckExists` はどの呼び出しも、変数の名前と値を示して失敗します。
フラグやオプションがその設定を上書きしていても失敗します。
変数が壊れたジョブを、気づかれないまま通過させないためです。

```text
[pbt] PBT_CHECKS="ten": invalid integer
```

`PBT_CHECKS=0` のように、解釈はできても設定の規則に反する値は、フラグに同じ値を与えたときと同じように失敗します。
メッセージは `[pbt] Checks(0): need at least one check` のようにオプションの名前を示します。
フラグやオプションがその設定を上書きすると値が置き換わるので、このエラーは起きません。
pbtが規則を検査するのは、フラグとオプションを適用したあとに残る設定です。

pbtが変数を読むのは `Check` の開始時で、テストバイナリの起動時ではありません。
`go test` は、テストが読んだ環境変数の値と合わせて、結果をキャッシュに保存します。
そのため、`PBT_CHECKS=5` の結果を `PBT_CHECKS=6` の実行に使うことはなく、変数が再び `5` になれば、その結果を使えます。
実行のたびに新しいランダムなシードが必要なジョブには、これまでどおり `-count=1` を付けます。

## 時間予算

`Budget(d)` か `-pbt.budget=d` は、探索に使える経過時間を制限します。
デフォルトのゼロは、時間による制限をかけません。
時計は保存したケースの再実行の後に動き始めます。
pbtは新しいケースの前に毎回時間を確かめます。
破棄したケース、標的型探索のステップ、`CheckCoverage` が延長した実行も対象です。

ケースの数の上限はそのまま有効なので、`Budget` は最低限の実行時間を約束しません。
指定した時間ほど走らせたいときは `Checks` を大きくしてください。
`Maximize` か `Minimize` を呼ぶプロパティでは、かわりに `SearchSteps` を大きくします。

```sh
go test -count=1 -run '^TestQueue$' -pbt.checks=1000000 -pbt.budget=30s
```

実行中のケースは、予算が尽きても最後まで走ります。
止まるおそれのあるプロパティには `go test -timeout` を使ってください。
再実行と縮小はこの予算の外にあり、失敗や証拠ごとの縮小は `ShrinkTime` が別に制限します。

`go test -timeout` が決める期限のために、探索が早く終わることはありません。
早く終わらせると、チェックの回数がマシンの負荷で変わってしまうからです。
期限に合わせて切り詰めるのは、探索の後の作業だけです。
縮小と `Causality` の分析は期限の少し前の打ち切り時刻で止まり、pbtは見つけたケースを保存して報告します。
その規則は[3章](03-shrinking.md#縮小がしないこと)にあります。
探索そのものを制限するには `Budget` を使ってください。

時間が尽きると、`Check` は `Checks` より少ないケースで通過することがあります。
集めた失敗は、そのまま失敗として縮小され、報告に載ります。
有効にしたヘルスチェックと `CheckCoverage` も実行を失敗にでき、未決のカバレッジの要求は失敗のままです。
`CheckExists` は、証拠が見つからなければ失敗します。

予算を使い切って通過した実行は、`Verbose` がなくても必ず要約を出します。
`TestSearchBudget` は `testing/synctest` を使い、1秒かかるケースを3つ、実際には待たずに走らせます。

```text
[pbt] OK, passed 3 checks in the 3s budget (seed 0x1)
```

## ケースを破棄する

`t.Assume(cond)` は条件が偽のとき現在のケースを破棄します。
PropErの `?IMPLIES` と同じです。
破棄したケースは通過にも失敗にも数えず、`Check` は別のケースを引きます。
`Skip`、`Skipf`、`SkipNow` も同じ働きです。
そのケースですでに失敗を記録していれば、後から破棄しても失敗は残ります。

<!-- snippet: properties_test.go#assume -->

破棄には予算があります。
破棄がチェック数の10倍を超えると、最後に破棄した理由を示して実行は失敗します。
大半のケースを破棄するプロパティは、主張しているより少ないことしか検査していないからです。
`Assume(b > 0)` より `IntMin(1)` のように、有効な入力を作る生成器があるならそちらを選んでください。

## セットアップとクリーンアップ

`Setup` オプションは各ケースの前に関数を実行します。
その関数は後片付けの関数を返してもよく、返した関数はケースの後に実行されます。
`t.Cleanup` はプロパティの中から同じ目的の関数を登録します。
クリーンアップは、ケースが失敗したかどうかに関係なく、ケースの後に登録と逆の順序で実行されます。

あるクリーンアップでパニックや破棄が起きても、残りのクリーンアップは実行されます。
プロパティがケースを破棄していても、クリーンアップで失敗すればケースは失敗になります。
クリーンアップで破棄しても、プロパティの失敗やパニックは消えません。
プロパティとクリーンアップの両方でパニックが起きた場合、報告にはプロパティのパニックが残ります。

<!-- snippet: properties_test.go#setup -->

## プロパティを組み合わせる

`Conjunction` は名前付きの複数のプロパティを同じケースで実行し、失敗したものの名前を示します。
後続のプロパティがケースを破棄しても、先行するプロパティの失敗は消えません。
`Deadline` は所定の時間より長くかかったケースを失敗にします。

<!-- snippet: properties_test.go#combinators -->

連言の失敗には、失敗した要素の名前が付きます。

```text
[pbt] error: non-empty: empty
[pbt] error: conjunction: [non-empty] failed
```

Goは実行中の関数を中断できないので、`Deadline` はプロパティが戻った後に経過時間を検査します。
戻ってこないプロパティは `go test -timeout` が捕まえます。
`Timeout` は `Deadline` の以前の名前で、引き続き使えます。

## 失敗を説明する

`t.OnFail(f)` は、報告されるケースについてだけ、縮小の後に実行される関数を登録します。
そこでログに出した内容は報告に載ります。
テスト対象のシステムの状態や計算の途中の値を表示する場所で、PropErの `?WHENFAIL` に当たります。

<!-- snippet: properties_test.go#onfail -->

## パニック

プロパティの中のパニックはケースを失敗にします。
報告にはパニックの値と、あなたのコードのフレームが載ります。
縮小器は同じ場所でパニックする最小のケースを探します。
パニックそのものを扱うプロパティのために、補助の関数が2つあります。

<!-- snippet: properties_test.go#panics -->

`Recover` は関数を実行し、パニックの値か `nil` を返すので、不正な入力でパニックすることをプロパティで主張できます。
`NoPanic` は関数を受け取り、その引数を `Make` で生成します。
`Make` は9章で説明します。
`WithType` と `WithField` のオプションで引数を絞れます。

## 1回の実行での複数の失敗

実行は通常、最初の失敗で止まり、それを縮小して報告します。
そのため、バグが2つある関数では、バグが1つずつしか見えません。
1つ目を直して再び実行して、ようやく2つ目に出会います。
`MaxFailures(n)` か `-pbt.failures=n` を指定すると、失敗の後も実行を続けます。
仕方の異なる失敗を最大 `n` 件集め、それぞれを縮小し、保存し、報告します。

<!-- snippet: failures_test.go#failures -->

```text
[pbt] failure 1 of 2: property failed after 6 passed checks and 9 shrink steps (size 4)
[pbt] s (StringOf(SampledFrom(10 values))) = "0"
[pbt] error: parsePort("0") accepted 0
[pbt] reproduce: go test -run '^TestPort$' -pbt.seed=0x1 -pbt.failures=2
[pbt] failure 2 of 2: property failed after 6 passed checks and 108 shrink steps (size 8)
[pbt] s (StringOf(SampledFrom(10 values))) = "7000"
[pbt] error: parsePort("7000") rejected a valid port
[pbt] reproduce: go test -run '^TestPort$' -pbt.seed=0x1 -pbt.failures=2
```

デフォルトでは、失敗した行が違うか、パニックの型か発生位置が違うとき、2つの失敗は異なるものとみなされます。
この区別は、3章で縮小を1つのバグにとどめていたものと同じです。
縮小器が途中で新しい仕方の失敗に出会えば、それも `n` 件のうちの1件になります。
どの失敗にも、`ShrinkTime` の時間がそれぞれ丸ごと割り当てられます。
テストの期限の前の打ち切り時刻は、すべての失敗で共通の1つです。
打ち切り時刻の後に縮小が始まる失敗は、見つけたままの形で保存して報告します。
2つ目の最小値7000は局所的な最小です。
本当の境界は6554ですが、そこへ至るには後ろの桁をより大きな数字にする必要があり、縮小器はそれを試しません。
保存した失敗はまとめて再実行され、保存済みのケースが再実行で失敗したときは、それ以上の失敗を探しません。
`CheckExists` はこのオプションを無視します。

いくつかの原因が1つのアサーションを共有するときは、原因ごとに安定した名前を `t.Signature` に渡してください。
すべての失敗が同じ行に届いても、`MaxFailures` は名前ごとに分けて集めます。
[3章の名前付きのポートの例](03-shrinking.md#失敗は同じものに保たれる)は、パーサーが受け付けてしまう不正なポートと、拒んでしまう正しいポートを分けています。

## 失敗を期待する

`CheckFails` は、プロパティがバグを見つけられることを確かめます。
前の節のパーサーのように、意図的に誤らせたコードに対してプロパティを実行してください。
`CheckFails` は反例をそれぞれ縮小して返します。
反例をテストのエラーとしては報告しません。
[12章](12-agents.md#プロパティが失敗することを確かめる)では、意図的に入れたバグでオラクルを1つずつ確かめるために使います。

<!-- snippet: check_fails_test.go#check-fails -->

`CheckFails` は `[]Failure` を返し、反例1件につき1つの要素が見つけた順に並びます。
`go test -v` では、リストがログに出す `Report` を確認できます。

```text
[pbt] property failed after 3 passed checks and 9 shrink steps (size 4)
[pbt] s (StringOf(SampledFrom(10 values))) = "0"
[pbt] error: parsePort("0") accepted 0
[pbt] reproduce: go test -run '^TestPortPropertyCatchesBug$'
```

| `Failure` のフィールド | 内容 |
| --- | --- |
| `Report` | そのケースのコンソール向けの報告。テストを再実行するコマンドを含む |
| `Messages` | そのケースが記録したエラー。`OnFail` が記録したものを含む |
| `Signature`、`HasSignature` | `t.Signature` で付けた名前と、ケースが名前を付けたかどうか |
| `Kind` | 最終的なケースで最初に起きた失敗の原因 |

失敗するケースであれば、どれでも期待を満たします。
意図的に入れたバグと関係のないパニックでも同じです。
まず `Kind` を検査し、次に名前かメッセージを検査してください。

| `Kind` | 原因 |
| --- | --- |
| `FailureAssertion` | ケースが `Errorf` や `Fatalf` のような、`T` の失敗させるメソッドを呼んだ |
| `FailurePanic` | コマンドの `Run` の外でプロパティがパニックした。`Pre`、`Post`、`Next` でのパニックと、`NoPanic` が捕まえたパニックを含む |
| `FailurePrecondition` | プログラムの実行時に、コマンドの `Pre` がfalseを返した |
| `FailurePostcondition` | コマンドの `Post` がエラーを返した |
| `FailureCommandPanic` | 逐次か並行のプログラムで、コマンドの `Run` がパニックした |
| `FailureNoInterleaving` | 並行のプログラムの枝のどの交互配置も、得られた結果を説明できない |
| `FailureDeadline` | プロパティが `Deadline` より長くかかった |

プロパティのパニックは `Messages` に要素を残しません。
パニックの文面は `Report` に入ります。

`MaxFailures(n)` を指定すると、`CheckFails` は最大 `n` 件の失敗を返します。
次のテストは[3章の名前付きのポートのプロパティ](03-shrinking.md#失敗は同じものに保たれる)を使い、両方の原因を要求します。

<!-- snippet: check_fails_test.go#check-fails-causes -->

`n` は上限です。
原因が1つしかないプロパティは失敗を1件だけ返し、エラーにはなりません。
そのため、このテストは件数が一致することを要求しています。
見つけた順序はこのテストが確かめたい契約に含まれないので、名前を整列してから比べています。
`t.Signature("")` も有効な名前を付けます。
`HasSignature` は、空の名前を付けたケースと、名前を付けなかったケースを区別します。

### 失敗するケースがない場合

実行が反例なしで終わると、`CheckFails` は `tb.Errorf` を呼び、nilを返します。
`Errorf` はテストを失敗にしますが、テストを止めません。
2つのリストが `Fatalf` で行っているように、結果に添字でアクセスする前に長さを検査してください。

すべてのチェックに通過した実行と、`Budget` が尽きるまで通過した実行は、失敗するケースを期待していたことを報告します。

```text
[pbt] expected a failing case, but 100 checks passed
[pbt] expected a failing case, but the 3s budget ended after 3 passed checks
```

探索を諦めた実行、カバレッジの要求を満たせなかった実行、ヘルスチェックに失敗した実行は、それぞれの診断だけを報告します。

```text
[pbt] gave up after 101 discarded test cases (0 passed); last reason: assumption failed; sources: Assume at check_fails_test.go:146 (101 discards)
[pbt] insufficient coverage:
[pbt]   large: 0.0% of 100 cases, required 50.0%
[pbt] health: HealthFilter: 629 of 729 cases were discarded; most by Assume at health_test.go:18 (629) (IgnoreHealth(HealthFilter) hides it)
```

これらの実行はどれも反例を見つけていないので、`CheckFails` は受け入れません。
こうした診断そのものを検査するには、`pbt.TB` を実装するレコーダーを `Check` に渡してください。
レコーダーの例は[12章](12-agents.md#失敗を調べる)にあります。

結果が空でなくても、テストが通過するとは限りません。
実行のエラーは、反例が見つかった場合も `tb` に届きます。
たとえば、pbtがJSONの報告を書き込めない場合や、探索が失敗を1件見つけた後、2件目を見つける前に諦めた場合です。

### 探索の設定とファイル

テストがオプションを渡さなければ、探索は `Seed(1)` と、[オプションとフラグ](#オプションとフラグ)の表のデフォルトを使います。
`CheckFails` は、`-pbt.seed`、`-pbt.checks`、`-pbt.startsize`、`-pbt.maxsize`、`-pbt.searchsteps`、`-pbt.budget`、`-pbt.failures`、`-pbt.coverage` のフラグを無視します。
`PBT_SEED` や `PBT_CHECKS` のように、最初の7つに対応する環境変数も無視します。
そのため、`go test` の実行全体に付けたこれらのフラグと変数は、探索が実行するケースを変えません。
縮小の時間は、これらに含まれません。
`-pbt.shrinktime` や `PBT_SHRINKTIME` で縮小の時間を短くすると、`CheckFails` が返す反例が変わることがあります。
オプションの `Seed`、`Checks`、`Sizes`、`SearchSteps`、`Budget`、`MaxFailures`、`CoverageGuided` はそのまま適用されます。
縮小の時間、因果の分析、ヘルスチェック、詳細なログ、JSONの報告、観測記録は、`Check` と同じようにオプション、フラグ、変数に従います。
10個の変数のどれかにpbtが解釈できない値があると、`CheckFails` の呼び出しも失敗します。

`CheckFails` は反例を保存せず、保存したケースを読みもしないので、意図的に入れたバグは `testdata/pbt` にファイルを残しません。
`TestdataDir`、`NoSave`、`NoReplay`、`ReplayFile`、`-pbt.nosave`、`PBT_NOSAVE`、`-pbt.replay` は効果を持ちません。
失敗したケースが再現することの確認と縮小は、これまでどおりメモリー上で再実行して行います。
報告の `reproduce:` の行は、`-pbt.*` のフラグを付けずにテストを実行します。

`Verbose` か `-pbt.v` を付けると、失敗を1件以上返した呼び出しは要約を1行ログに出します。
2つのリストの要約は次のとおりです。

```text
[pbt] failed as expected after 3 passed checks (seed 0x1)
[pbt] failed as expected with 2 failures after 6 passed checks (seed 0x1)
```

## シード、保存したケース、再実行

探索で失敗が見つかると、`reproduce:` の行に、同じシードでテストを再実行するコマンドが表示されます。
`-pbt.checks`、`-pbt.startsize`、`-pbt.maxsize`、`-pbt.searchsteps` は、フラグか環境変数でデフォルトと異なる値を指定し、テストがその値を使った場合に、コマンドにも入ります。
これらの値が、探索がどのケースまで到達するかを決めるからです。
4つのうちどれかの変数が設定されていると、値がデフォルトと同じでも、コマンドには `-pbt.checks=100` のようにフラグが入ります。
これも、テストがその値を使った場合に限ります。
再実行ではフラグが変数より優先されます。
テストコードのオプションは、再実行でもそのまま適用されます。
コマンドは、`PBT_*` の変数がないシェルで実行してください。
シードとこの4つのフラグは変数があっても同じ探索になりますが、`PBT_BUDGET` と `PBT_FAILURES` は再実行にも適用されます。
カバレッジ誘導探索はプロセス全体のカバレッジに依存するので、保存したケースを再実行してください。

`-pbt.v` か `Verbose()` を付けると、`Check`、`CheckFails`、`CheckExists` を呼び出すたびに、pbtは `[pbt] start: reproduce with` に続けて探索を再現するコマンドをログに出します。
この行は最初のケースの前に、保存したケースがあればその再実行の前に出ます。
`-pbt.replay=FILE` で指定したケースを再実行するには、このコマンドに同じフラグを付けてください。
`CheckFails` のコマンドには `-pbt.*` のフラグが付きません。
テストがタイムアウトしてもこの行を読めるように、`go test -v` か `go test -json` を使ってください。
どちらも指定しないと、Goはログをバッファーにためるので、タイムアウトでパニックが起きるとログが失われます。

このコマンドは、元の実行と同じバージョンのプロパティのコードとpbtで実行してください。
pbtを更新すると、同じシードから生成されるケースが変わることがあります。
v0.3.2では整数生成の修正により、一部のシードで生成結果が変わります。
v0.4.0では、一部の再帰的な型について `Make` が生成する値が変わり、縮小器が別の、より小さなケースに到達することがあります。
保存済みのケースは、その選択の列を、インストールされているバージョンの生成器に通して再生します。
pbtを更新した後は、再帰的な型に `Make` を使うプロパティの保存済みケースが、別の値を作ることがあります。

失敗したケースは `testdata/pbt/<テスト名>/<ハッシュ>` にもテキストファイルとして保存されます。
サイズ、コメントとして取り出した値、そして選択の列が入っています。
同じテストの以後の `Check` は、新しいケースを生成する前に保存済みのケースを再実行し、まだ失敗するなら失敗にします。
回帰ケースがコードとともにバージョン管理に入るわけです。
バグを直した後も、このファイルは回帰テストのケースとして残してください。
削除すればその再実行はなくなりますが、実行を通すためだけに削除しないでください。
この挙動を調整するオプションが3つあります。
`NoSave` は実行に書き込みをさせません。
`NoReplay` は保存済みケースを飛ばします。
`ReplayFile` またはフラグ `-pbt.replay=FILE` は、どのテストでも保存済みファイルを1つ再実行します。
あるテストのケースを別のテストに渡すときや、CIのログにある失敗を手元で再現するときに使います。
`go test` は各テストバイナリをパッケージのディレクトリで実行します。
そのため、報告にある `testdata/pbt/...` のような相対パスを `-pbt.replay` に渡すと、そのディレクトリが基準になります。

`HealthStale` は、保存した取り出しのコメントが今の再実行の取り出しと異なるとき、デフォルトで警告します。
生成器が変わると、同じ選択が別の入力になることがあります。
警告にある保存時の文字列と今の文字列を比べ、元の値をまだ試す必要があるなら、その値を明示的にテストしてください。
陳腐化したケースの再実行が通過しても、元の回帰が直ったことの証明にはなりません。

比較は文字列として描画した値で行い、値の深い比較は行いません。
切り詰めで変化が隠れることがあり、ポインターや独自の書式のように描画が安定しない取り出しは比較しません。
再実行は保存したコメントを書き換えません。

`HealthStale` は、保存したケースの再実行を `Assume`、`Skip`、生成器のどれかが破棄したときにも警告します。
pbtは破棄された再実行をテストとして数えず、実行は通過したままになります。
ほとんどの場合、再実行はアサーションの前で止まります。
次のプロパティは、以前のバージョンが失敗し、pbtがそのケース `n = 500` を保存したものです。
`Assume` は、その後の変更で加わりました。

<!-- snippet: replay_test.go#discarded-replay -->

```text
[pbt] health: HealthStale: saved case "testdata/pbt/TestHalf/94d22fc0bd876b0965b361daad874c75" is stale: the replay was discarded by Assume at replay_test.go:21 (assumption failed), so it does not count as a test (CheckHealth(HealthStale) makes this fail; IgnoreHealth(HealthStale) hides it)
```

警告は、ファイルと、ケースを破棄したものを示します。
`Assume` や `Skip` ならその行、引き直しを諦めた `Filter` のような生成器ならその理由です。
その入力がプロパティの対象でなくなったのなら、ファイルを削除してください。
その入力をまだ試す必要があるなら、通常のテストで試してください。
再実行は破棄されたままになるからです。

`CheckHealth(HealthStale)` か `-pbt.checkhealth=stale` を付けると、どちらの警告も通過した実行を失敗にします。
`IgnoreHealth(HealthStale)` はどちらの警告も隠します。

## 機械可読の出力

`ReportJSON(path)` か `-pbt.json=path` は、`Check`、`CheckFails`、`CheckExists` のたびにJSONを1行追記します。
デフォルトの空のパスでは出力しません。
親ディレクトリは先に作っておいてください。
スキーマの名前は `go.ymotongpoo.com/pbt/report/v1` で、読む側は知らないフィールドを無視してください。

| フィールド | 内容 |
| --- | --- |
| `test`、`seed`、`kind`、`status`、`errors` | テスト名、16進数のシード、`check` か `exists`、結果、エラーメッセージ |
| `expect` | `CheckFails` のすべての報告で `failure`。`Check` と `CheckExists` の報告にはない |
| `checks_passed`、`rejected`、`discards` | 探索の件数。再実行と縮小は含まない。`rejected` は失敗した候補の数 |
| `budget_exhausted`、`durations_seconds` | 時間で探索が終わったか。全体、探索、縮小の所要時間 |
| `failures`、`witness` | `identity`、`headline`、`draws`、`saved_path`、`reproduce`、`messages`、`logs`、`panic`、`stateful` を持つケース |
| `saved_cases` | `path`、`source`、`status`、`identity`、`stale`、`error` を持つ再実行の記録 |
| `health`、`statistics`、`objectives` | 診断、ラベル、カバレッジの要求、測定値、最良の効用 |

`status` は `passed`、`failed`、`gave_up`、`no_witness`、`error` のどれかです。
取り出しの値は描画した文字列で、`ReportLimit` と `ReportDepth` に従います。
有限でない数は、文字列の `NaN`、`+Inf`、`-Inf` で表します。
文字列はHTML向けにエスケープしないので、`<nil>` や `&T{...}` はテキストの報告と同じ形で現れます。

[`CheckFails`](#失敗を期待する) の報告は、`status` が何であっても `"expect": "failure"` を持ち、`kind` は `check` のままです。
`Check` と `CheckExists` の報告にこのキーはなく、pbt v0.8.5以前の報告にもありません。
`status` は、これまでどおりプロパティの実行の結果を記録します。
プロパティが意図的に入れたバグを検出したときは `failed` で、どのケースも失敗しなかったときは `passed` です。
このキーを持つ報告では、かわりに2つの配列を読んでください。
`failures` が空でなければ、期待は満たされています。
`errors` が空でなければ、pbtはその呼び出しを含むテストを失敗にしています。
1つの報告で両方が成り立つこともあります。
たとえば、探索が失敗を1件見つけた後、2件目を見つける前に諦めた場合です。
退行を探すプログラムは、[12章の比較](12-agents.md#通過したままの変更を確かめる)のように、このキーを持つ報告を先に除きます。

取り出しはそれぞれ `label`、`generator`、`value`、`depth`、`go`、`go_reason` を持ちます。
`value` はケースの終わりの値を描画した文字列で、`ReportLimit` と `ReportDepth` に従います。
`go` は、`Draw` が返した時点の値を表すGoの式です。
プロパティがスライスやマップをその場で書き換えても、書き換える前の値が残り、途中で切り詰めることもありません。
トップレベルのスカラーには、型のない定数のままでは別の型で宣言されてしまう場合に、`int8(-3)` のような変換が付きます。
`int`、`bool`、`string`、`float64` の値には変換が付きません。
`go` が扱うのは `bool`、`string`、整数と浮動小数点数の型、それらを要素とする名前のないスライス、配列、マップ（`[]int`、`[3]uint8`、`map[string][]float64` など）です。
Goでは `rune` と `int32`、`byte` と `uint8` を区別できないので、これらは `int32(48)` や `[]uint8{104, 105}` の形で現れます。

pbtが値を式にできないとき、`go` は `null` になり、`go_reason` に理由が入ります。
`go` があるときの `go_reason` は空文字列です。

| `go_reason` | 原因 |
| --- | --- |
| `nested_draw` | ジェネレーターの中のラベル付きの取り出し（`depth` が1以上） |
| `unfinished_draw` | ジェネレーターの中でケースが失敗したか破棄された |
| `unsupported_type` | `type Celsius int8` のような名前付きの型、構造体、ポインター、インターフェース、複素数（要素の型も含む） |
| `non_finite_float` | パッケージ `math` が必要になる `NaN`、`+Inf`、`-Inf` |
| `negative_zero` | リテラルで書けない `-0.0` |
| `too_long` | 65,536バイトを超える式 |

pbtが `go` を書くのはJSONの報告を出力する実行だけで、`testdata/pbt` に保存するファイルの形式は変わりません。
このフィールドは、報告を書いたその実行で取り出した値を表します。
後から再実行したときの報告には、今のジェネレーターが保存された選択から作った値が入るので、`stale` が `false` でも元の値と異なることがあります。
元の入力を残すには、ケースが最初に失敗したときに `-pbt.json` を付けて実行してください。

`witness` は `CheckExists` が成功したときだけ現れます。
ケースの `messages` と `logs` には、`OnFail` の出力も含めて、報告のエラーとログの行がそれぞれ順に入ります。
pbtは報告するケースごとにコールバックを1回、JSONを組み立てる前に実行します。
`panic` は `null` か、テキストの報告に載る値の文字列 `value` とスタックフレーム `frames` を持ちます。

`stateful` は `null` か、最初のステートフルな失敗を記録したオブジェクトです。
`mode` は `sequential` か `parallel` です。
`failure` は `precondition`、`postcondition`、`panic`、`no_interleaving` のどれかです。
`branch` と `step` の番号は1から始まり、該当しない場合は0です。
`command` は呼び出しの形で、`error` はエラー、`model_state` はログに載るモデル状態か `null` です。
`history` は逐次実行の呼び出しか並行実行の前段を、`branches` は実行した枝ごとの履歴を持ちます。
履歴の各要素には `step`、`var`、`call`、`result`、`panic` が入ります。
パニックした呼び出しでは `result` が空になり、`panic` に値の文字列が入ります。
それ以外では `panic` は `null` です。
`stateful` の結果、パニックの値、エラー、モデル状態には `ReportLimit` が適用されます。

`saved_cases` には、明示的に指定した再実行（`source: "replay"`）が先に入り、続いてテストデータのディレクトリのファイル（`source: "testdata"`）がファイル名順に入ります。
明示的に指定したファイルが同じディレクトリにあっても、1つのパスは1度だけ載ります。
`NoReplay` はディレクトリを対象から外し、`CheckExists` は空の配列を出力します。
ケースの `status` は `fails`（失敗）、`passes`（通過）、`discarded`（プロパティか生成器が破棄）、`invalid`（読み取りか復号に失敗）、`not_replayed`（失敗数の上限に達した後に列挙）のどれかです。
`fails` の場合だけ `identity` に失敗の識別子が入り、`invalid` の場合だけ `error` にエラーが入ります。
それぞれ、ほかの状態では空文字列です。
`stale` は、再実行の取り出しが保存済みのコメントと食い違うことを示し、`HealthStale` が無効でも設定されます。
この値は取り出しの比較の結果だけを表すので、`discarded` のケースでも `false` になることがあります。
自動で再実行したケースが通過すると、`Verbose` または `-pbt.v` は `[pbt] saved counterexample <path> passes; go test replays it until the file is deleted` と1行出力します。

<!-- snippet: run_output_test.go#machine-output -->

`TestMachineReadableOutput` は両方のファイルを確かめます。
次はそのJSONの報告から、所要時間、統計、空のコレクションを省いたものです。
載せたフィールドの値は、取得したままです。

```json
{"schema":"go.ymotongpoo.com/pbt/report/v1","test":"TestRecordedRun","seed":"0x1","kind":"check","status":"passed","checks_passed":3,"rejected":0,"discards":0,"budget_exhausted":false}
```

`Observations(dir)` か `-pbt.observe=dir` は、Tycheが読むOpenPBTStatsの記録を追記します。
デフォルトの空のディレクトリでは記録しません。
pbtはディレクトリを作り、`observations/TestRecordedRun.jsonl` のように、整えたテスト名ごとに1ファイルを書きます。
サブテストの名前はサブディレクトリになります。
整えた名前は衝突することがあり、同じファイルに入った記録は `property` と `run_start` で区別します。

`test_case` の記録には、入力、結果、生成の段階、特徴量、所要時間が入ります。
所要時間は、入力の生成とテストの実行を分けて記録します。
再実行と縮小の試行も記録になります。
`metadata.final=true` の付いた `minimal` の記録はスナップショットで、もう一度実行したものではありません。
実行の最後には `info` の記録が入ります。
`coverage` のフィールドは、`CoverageGuided` を使っても今は `null` です。

記録の特徴量には、そのケースの統計が、Tycheが描く形で入ります。

| 呼び出し | 特徴量 | 値 |
| --- | --- | --- |
| `Classify(cond, label)` | `label:<label>` | そのラベルの呼び出しのどれかで `cond` が成り立てば `"true"`、どれでも成り立たなければ `"false"`。ケースがそのラベルを分類しなければキーがない |
| `Collect(v)` | `collect`、続いて `collect#2`、`collect#3`、… | 呼び出した順の、各値の `%v` の文字列 |
| `Aggregate(values...)` | `aggregate:<value>` | ケースがその値を記録した回数 |
| `Measure(name, x)` | `measure:<name>` | ケースの最後の標本 |
| `Cover(cond, pct, label)` | `cover:<label>` | ケースがラベルに当たれば `1`、当たらなければ `0` |
| `Maximize`、`Minimize` | `target:<name>` | 効用。`Minimize` は符号を反転した値を書く |

有限でない数は、JSONの報告と同じく文字列の `NaN`、`+Inf`、`-Inf` です。
Tycheは、値が文字列の特徴量を値ごとの割合として描きます。
そうした特徴量がプロパティに2つ以上あると、Tycheは代わりにそのうち2つを掛け合わせたモザイク図を1つ描きます。
モザイク図では、特徴量を持たないケースが除かれます。
そのため `Classify` は、ラベルを分類したケースには必ず `"true"` か `"false"` を書きます。
こうすると、どちらの図にもラベルが付いたケースの割合が出ます。
`Collect` は、PropErが `collect` について表示する統計と同じく、値ごとの割合をグラフにします。
コンソールの統計とJSONの報告は、これまでどおり `Collect` の呼び出しと、成り立った `Classify` の呼び出しを文字列ごとにまとめて数えます。

シードが1のとき、上のリストの3つのケースはどれも `n = 0` を取り出し、どの記録にも次の特徴量が入ります。
`n` が奇数のケースでは、値が `"false"` になります。

```json
{"label:even":"true"}
```

```sh
go test -count=1 -pbt.json=runs.jsonl -pbt.observe=observations
```

このコマンドの相対パスも、パッケージのディレクトリが基準になります。
そのため、複数のパッケージを走らせると、プロパティを実行した各パッケージのディレクトリに `runs.jsonl` と `observations` ディレクトリができます。
JSONの報告にはテストの名前が入りますが、パッケージの名前は入りません。
複数のパッケージの報告を区別するには、[12章のループ](12-agents.md#通過したままの変更を確かめる)のように、パッケージごとに別のファイルを絶対パスで指定してください。

ログの転送エージェントでこれらのファイルを読み、記録や集計した件数をログやメトリクスのバックエンドへ送れます。
pbtはファイルを手元に書くだけで、ネットワークには送りません。
観測記録はバッファーにためて実行の最後に書き出すので、異常終了するとバッファーの中の記録が失われることがあります。
書き込みに失敗するとテストは失敗します。
求められた出力を届けられなかったからです。

## Tycheで観測記録を見る

[Tyche](https://github.com/tyche-pbt/tyche-extension) は、これらの記録を描くVS Codeの拡張機能です。
ケースの結果、重複した入力、特徴量のグラフ、所要時間を表示します。
Tycheは、設定の `tyche.observationGlobs` でファイルを探します。
デフォルトの値は、HypothesisとQuickCheckのディレクトリである `**/.hypothesis/observed/*.jsonl` と `**/.quickcheck/observations/*.jsonl` だけです。
ワークスペースの `.vscode/settings.json` に、`-pbt.observe` に渡すディレクトリのglobを足してください。
この設定はデフォルトの値を置き換えます。
ディレクトリの後ろの `**` は、サブテストのサブディレクトリにも一致します。

```json
{
  "tyche.observationGlobs": ["**/observations/**/*.jsonl"]
}
```

Tycheが自分から起動するのはPythonやHaskellなどの言語だけで、Goでは起動しません。
実行の後でコマンドパレットを開き、**Tyche: Refresh Live View** を実行してください。
このコマンドはTycheを起動し、globに一致するファイルをすべて読み込みます。
その後のTycheはファイルを監視し、後の実行で変わったファイルから表示を描き直します。
実行で新しいファイルができたときは、もう一度コマンドを実行してください。

pbtは実行をまたいでファイルに追記します。
Tycheはプロパティごとに最新の実行、つまり `run_start` が最も大きい記録だけを表示します。
そのため、古い実行の記録がファイルに残っていても表示は変わりません。
