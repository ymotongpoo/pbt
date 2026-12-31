# エージェントでプロジェクトをテストする
<!-- summary: コーディングエージェント向けの作業手順。プロジェクトの契約からプロパティを導き、オラクルを選び、境界で成り立つ8つの法則を検討する。生成器を組み、分布を調べ、意図的に入れたバグをCheckFailsで検出できるか確かめ、長い探索を走らせ、失敗を再実行して切り分け、証拠を添えてバグを報告し、通過したままの変更を確かめる。 -->

まず、失敗したときにプロジェクトにとって意味のある、少数のプロパティから始めてください。
プロパティごとに、期待する振る舞いの出典と結果を一緒に記録しておきます。
役に立つ結果とは、プロジェクトの契約と食い違うことを再現でき、その証拠を残すテストが付いているものです。

## 契約を確かめる

テスト対象のコードのドキュメント、公開されている型、既存のテスト、フィクスチャーを読んでください。
プロジェクトが従うと約束している規格も探します。
これらの資料が、妥当な入力、許されるエラー、期待する結果を定めます。
オラクルを選ぶ前に、資料どうしの食い違いを記録しておきます。

基本的な規則からもプロパティが得られます。
妥当なリクエストでパニックしないこと、保存したデータが消えないこと、操作が終わることです。
規則ごとに、その適用範囲を書いておいてください。
例えば、不正な入力でパニックすることがドキュメントに書かれていれば、妥当な入力についての約束には反しません。

バグがあったときに最も害の大きい場所をいくつか選びます。
それぞれについて、入力の定義域、期待する結果、それを求める出典を書き出します。
該当する文があれば引用してください。
契約があいまいなままなら、要件を作り出さずに、決まっていない点を特定します。

## オラクルを選ぶ

**オラクル**は、観測した結果が正しいかどうかを判定する仕組みです。
手間の少ないものから始め、別の種類の誤りを捉えられる箇所に独立した検査を足してください。

| オラクル（手間の少ない順） | プロパティとpbtの道具 |
| --- | --- |
| パニックしない | [NoPanic](04-properties.md#パニック)で型から関数の引数を生成するか、`Check` の中で関数を呼ぶ。パニックはケースを失敗にする |
| 往復 | `ForAll` か `Draw` で値を生成し、符号化して復号し、`Fatalf` で比べる。ドキュメントにある正規化は考慮する。[生成器](01-generators.md)と[形式](10-formats.md)を参照 |
| [許される結果の集合](#許される結果の集合と照らし合わせる) | 入力に対して契約が許す結果をすべてモデルから返す。各結果を許す条項を示し、`slices.ContainsFunc` で観測した結果が集合に含まれるかを確かめる。[RunParallel](06-parallel.md#検査の意味)も、すべての事後条件を満たす枝の交互配置が1つでもあれば実行を受け入れる |
| 参照モデル | 期待する状態の小さなモデルを持ち、[Commandsと事後条件](05-stateful.md)で操作を比べる。ケースごとにシステムをリセットする |
| 各ステップの後の不変条件 | 保存則、順序、所有関係を各コマンドの `Post` で確かめる。`Post` が見るのは `Next` の前のモデル |
| メタモルフィックな検査 | 1つの入力を取り出して変換し、関係する結果を1つのプロパティの中で比べる。例えば、順序に依存しないとドキュメントにある操作は、並べ替えても結果が変わらない |
| 差分の検査 | 取り出した同じ入力を独立した2つの実装に渡し、`Fatalf` で結果を比べる。先に、その入力の定義域で両者の契約が一致することを確かめる |

止まるおそれがあるなら、`go test -timeout` を設定してください。
[Deadlineのコンビネーター](04-properties.md#プロパティを組み合わせる)は、呼び出しが戻った後でしか経過時間を確かめません。
2つの実装の違いは調べるべき証拠であって、どちらかの実装が誤っていることの証明ではありません。

### 許される結果の集合と照らし合わせる

契約で複数の結果を許しているときは、今の実装が返す結果だけを正解にしないでください。
例えば、`notify(a, b)` は異なる2人に1回ずつ通知し、順序はどちらでもよいという契約だとします。
戻り値は通知した順に受信者のIDを並べたものです。

「順序はどちらでもよい」ので、`[a, b]` と `[b, a]` のどちらも正解です。
[TanStack Oraclesの例](https://github.com/TanStack/oracles/blob/442421d/packages/oracles/docs/model-styles.md#6-an-allowed-set-of-outcomes)を参考に、この契約を逐次テストで確かめます。
通知の漏れや重複を検出するために、通知の記録全体を各候補と比べます。

<!-- snippet: agents_test.go#allowed-set -->

## 境界で成り立つ法則を検討する

まず、ストレージサービスを呼び出す箇所など、処理がシステムの境界を越えるところを選びます。
境界の両側で、どの結果が一致する必要がありますか。
呼び出しが失敗したとき、呼び出し元からどのような影響を観測できますか。

[TanStack Oracles](https://github.com/TanStack/oracles/blob/442421d/packages/oracles/docs/guide.md#reusable-boundary-laws)を参考にした次の問いから、契約に根拠のあるプロパティを探してください。
当てはまらない法則には理由を書き添えます。
例えば、キューが最も古い要素を返すと約束していても、読み取り回数には上限を設けていないことがあります。

| 法則 | 契約についての問い | Goでの確かめ方 |
| --- | --- | --- |
| 表現の対称性 | 同じ意味の入力は、表記が違っても同じ結果か、仕様に定めた同じエラーを返すか | `Map` で1つの値から2つの表記を作り、結果を比べる。[数値の前後に空白を入れる例](https://github.com/ymotongpoo/pbt/blob/v0.8.5/examples/discovery/ch04/book_test.go#L14-L53)を参照 |
| 改名に対する不変性 | 契約上、キーには識別子以外の意味があるか | 自由に改名できるなら、`SampledFrom` で未使用のキーを選ぶ。入力中の同じキーをすべて置き換え、名前の変更分を考慮して結果を比べる |
| 送信側と受信側の一致 | 送信側が渡した値の意味を受信側で復元できるか | `Make` か `pbtgen` で送信側の型の値を生成し、実際のエンコーダーと受信側のデコーダーに通す。[仕様にある正規化](https://github.com/ymotongpoo/pbt/blob/v0.8.5/examples/discovery/ch06/ch06_test.go#L157-L180)を考慮する |
| [構築途中の後始末](#ファイルを開く途中で失敗したときの後始末) | 準備に失敗したらどのエラーを返すか。誰が各資源を解放するか | `IntRange` で何番目の操作を失敗させるか選び、解放も失敗させる。元のエラーを確かめ、資源ごとに解放回数を数える |
| 待機中の状態変化 | 呼び出し元が待機中の処理をキャンセルしたら、何を返すか | チャネルで処理を止め、キャンセルや期限切れなどの事象を生成する。その事象を起こしてから処理を再開し、結果を確かめる。タイムアウトには `testing/synctest` を使う。`ParallelCommands` だけでは[枝をまたぐ実行順序](https://github.com/ymotongpoo/pbt/blob/v0.8.5/examples/discovery/ch16/ch16_test.go#L533-L577)を見落とすことがある |
| [実物とフェイクの一致](#フェイクと実際のファイルシステムを比べる) | テストで使う操作について、フェイクの振る舞いは実際の依存先と一致するか | `Commands` で操作列を1つ生成する。両方を同じ初期状態から始めてその列を実行し、呼び出し元から見える結果を比べる |
| 最小限の入力による分類 | 分岐ごとに必要な情報だけを与えても正しく分類できるか | 分岐ごとに生成器を作って `OneOf` で選び、余分な手がかりを省く。[毎回すべての分岐について `Cover` を呼び、`CheckCoverage` を有効にする](https://github.com/ymotongpoo/pbt/blob/v0.8.5/examples/discovery/ch18/ch18_test.go#L150-L164) |
| [結果と処理量](#値の確認に加えて取得回数を数える) | 結果を返すまでの処理量に契約上の上限があるか | 値を確かめ、フェイクで操作の回数を数える。`Deadline` が測るのは経過時間 |

例えば、IDか名前で検索できるとします。
名前に数字だけの文字列も使えるなら、`{"name":"0"}` と `{"id":"0"}` を試してください。
種別を示す `kind` フィールドまで付けると、数字だけの文字列をすべてIDとみなすバグを見逃すことがあります。

以下の3つのプロパティは、テスト対象のコードを引数で受け取ります。
`docs/guide/snippets/laws_test.go` では、それぞれのプロパティを、意図的にバグを入れた実装に対しても実行します。
レポートは `Seed(1)` で実行した結果の抜粋です。

### ファイルを開く途中で失敗したときの後始末

`openFiles` は4つのファイルを順に開きます。
途中で失敗したら、それまでに開いたファイルをそれぞれ1回ずつ閉じる必要があります。
閉じる処理でエラーが起きても、呼び出し元にはファイルを開けなかったときのエラーを返す約束です。
両方を一度に確かめるため、フェイクはファイルを閉じるたびにエラーを返します。

<!-- snippet: laws_test.go#partial-cleanup -->

`TestPartialCleanupReport` では、ファイルを閉じる処理が一度でも失敗すると、後始末のループを抜けます。
3つ目のファイルを開けなかったときに、2つ目が開いたまま残ります。

```text
[pbt] fail at (IntRange(0, 3)) = 2
[pbt] error: opened [1 1 0 0], closed [1 0 0 0], want [1 1 0 0]
```

### フェイクと実際のファイルシステムを比べる

このテストで使うのは、`a` と `b` というファイルに対する2つの操作だけです。
書き込みは内容を置き換えます。
読み取りは空のファイルと存在しないファイルを区別します。
`fileHarness` のコマンドは、その時点で設定してある保存先を使い、読み取るたびに結果を `h.reads` に記録します。

操作列を生成するのは1回だけです。
2回目の実行の前に保存先を切り替え、読み取り結果の記録を空にします。
縮小中も含めて、ケースごとに新しいディレクトリとフェイクを用意します。

<!-- snippet: laws_test.go#provider -->

`TestFileAgreementReport` のフェイクは既存のファイルに追記します。
空文字列を書き込むと、フェイクにだけ元の内容が残ります。

```text
[pbt] ops (Commands) = Program{
[pbt]     var1 = write("b", "x")
[pbt]     var2 = write("b", "")
[pbt]     var3 = read("b")
[pbt]   }
[pbt] error: disk [""], fake ["x"]
```

### 値の確認に加えて取得回数を数える

`lookupBatch` は、重複も含めて入力のキーごとに1つずつ、入力順に値を返す必要があります。
さらに、一括処理の中で同じキーの値を取得する回数は1回までと約束しています。
キーが重複しやすいように、狭い範囲から値を取り出します。

<!-- snippet: laws_test.go#value-work -->

`TestBatchLookupReport` の実装は、同じキーが現れるたびに値を取得し直します。
返した値の検査は通過します。

```text
[pbt] keys (SliceOfN(IntRange(0, 3), 0, 12)) = []int{0, 0}
[pbt] error: fetch(0) ran 2 times, want at most 1 for result [17 17]
```

## 契約を突く入力を組む

広い生成器を `Filter` や `Assume` で絞るより、[妥当な入力を組み立てる生成器](01-generators.md)を選んでください。
依存するフィールドには `Bind` を、選択肢の配分には `Frequency` を使います。
既存のテストやフィクスチャーにある境界の値も、生成した値と一緒に入れます。
不正な入力についてのプロパティは分けておき、期待するエラーを明示したままにします。

規格に沿った文字列の入力には、[formatパッケージ](10-formats.md)を使ってください。
プロジェクトが規格の文法全体を受け付けるのか、一般的な形だけを受け付けるのかを確かめます。
Goの型には[Makeかpbtgen](09-types.md)を使い、型で表せない制約はフィールドの上書きで与えます。

ステートフルなコードには、[コマンドの列](05-stateful.md)を生成してください。
個々の呼び出しを独立に試すだけでは、期限の切れたリースや、未処理の仕事を残して閉じたキューのような状態にはまず届きません。
モデルを変えるのは `init` と `Next` だけにし、生成器と検査はモデルを読むだけにします。
外部の状態、時計、資源は、縮小や診断のための再実行も含めて、実行のたびにリセットしてください。

毎回特定の状態から操作を試すプロパティでは、[先頭のコマンドを固定します](05-stateful.md#先頭のコマンドで状態を作る)。
固定したコマンドがすべて入るように `Length` で最小長を指定し、その後の操作を生成します。
その状態に至るまでの操作も探索できるように、通常のプロパティも残してください。

分布は[Classify、Cover、CheckCoverage](02-distribution.md)で測ります。
失敗したときの影響が大きい操作と、境界値のケースにはラベルを付けます。
ある種類のケースが欠けると実験が成り立たないなら、最低限の割合を要求してください。
チェック数を増やす前に、ヘルスチェックの警告を確かめます。
大きな探索で選択の重複が無駄になるなら、`WarnHealth(HealthDuplicate)` を有効にします。

## プロパティが失敗することを確かめる

通過した結果を信頼する前に、意図的にバグを入れ、想定した理由でプロパティが失敗することを確かめてください。
[`queueProperty(newQueue)`](05-stateful.md#失敗を読む)のように、プロパティが実装を引数で受け取る形にします。
バグを入れるのはテストコードだけです。
チケットを取り除き忘れるキューは、本物のキューを包み、チケットを閉じる処理だけを変えた変異体です。
オラクルごとに少なくとも1つの変異体を試してください。
オラクルがバグを検出できると確かめるまでは、プロパティが通過しても根拠としては弱いままです。

検査をテストスイートに残すには、[`CheckFails`](04-properties.md#失敗を期待する) を使います。
`CheckFails` は、どのケースも失敗しなければテストを失敗にします。
失敗するケースがあれば、縮小した反例を返し、反例をエラーとしては報告しません。
`testdata/pbt` には何も保存せず、`-pbt.seed` などの探索のフラグと、それに対応する環境変数も無視します。
そのため、スイート全体に対するこれらの設定は、`CheckFails` が生成するケースを変えません。
縮小の時間を短くすると、返される反例が変わることがあります。

失敗するケースであれば、どれでも `CheckFails` の期待を満たします。
変異体やテストコードのパニックでも同じです。
意図的に入れた原因でだけテストが通過するように、失敗の `Kind` とメッセージを検査してください。
チケットを取り除き忘れるキューでは、その原因は `open` の事後条件です。

<!-- snippet: agents_test.go#check-mutant -->

複数の結果を許すオラクルは、通過する側と失敗する側の両方を確かめてください。
[通知のプロパティ](#許される結果の集合と照らし合わせる)は、通知の順序を逆にした変異体では通過しなければなりません。
契約がどちらの順序も許しているからです。
`a` に2回通知して `b` には通知しない変異体では失敗しなければなりません。
`[a, b]` だけを要求するプロパティは、1つ目の変異体を拒んでしまいます。
通知の数だけを数えるプロパティは、2つ目の変異体を受け入れてしまいます。
通過しなければならない変異体は `Check` で、重複して通知する変異体は `CheckFails` で実行します。

<!-- snippet: agents_test.go#allowed-set-mutants -->

ある条件が成り立つときだけアサーションを評価するなら、分岐の前に、すべてのケースでその条件を `Cover` に渡してください。
最低割合に正の値を指定して `CheckCoverage` を有効にすると、アサーションが一度も実行されない場合にテストが失敗します。
詳しくは[カバレッジを検査する](02-distribution.md#カバレッジを検査する)を参照してください。
カバレッジの不足は実行のエラーであって反例ではないので、[`CheckFails` は受け入れません](04-properties.md#失敗するケースがない場合)。
カバレッジの不足を検査するテストは、意図的に入れたバグのテストと分けておいてください。

オラクルは実装から独立させてください。
同じアルゴリズムで期待値を計算すると、実装と同じ誤りを繰り返すことがあります。
[オラクルを選ぶ](#オラクルを選ぶ)の表から、実装とは独立した検査を選びます。

## 段階を踏んで走らせる

まず、変更したパッケージをデフォルトの100チェックでコンパイルして実行します。
統計と警告を確かめてから、ケースの数を増やし、記録したいくつかのシードで試してください。
次のコマンドは、今のパッケージに `TestQueue` という名前のプロパティがあるものとしています。

```sh
go test -count=1 -run '^TestQueue$' -pbt.v
go test -count=1 -run '^TestQueue$' -pbt.checks=10000 -pbt.seed=1
go test -count=1 -run '^TestQueue$' -pbt.checks=10000 -pbt.seed=2
go test -count=1 -run '^TestQueue$' -pbt.checks=1000000 -pbt.budget=30s -pbt.seed=3
```

[Budget](04-properties.md#時間予算)は探索の時間に上限を設けますが、ケースの数の上限で先に終わることもあります。
標的型のプロパティでは `-pbt.searchsteps` を大きくしてください。
どちらの設定も、止まった呼び出しを中断しません。

`-pbt.failures=3` を使うと、1回の実行で複数の原因を集められます。
原因が同じアサーションの位置を共有するときは、安定した[Signatureの名前](03-shrinking.md#失敗は同じものに保たれる)を付けてください。
`-pbt.json=runs.jsonl` で出力したJSONから `failures[].messages`、`failures[].stateful`、`saved_cases` を読みます。
コンソールの出力を解析せずに、アサーションのメッセージ、コマンドの履歴、再実行の結果を確認できます。
[Tycheが読むOpenPBTStatsの記録](04-properties.md#機械可読の出力)には `-pbt.observe=observations` を使います。

入れ子の比較のせいでランダムな探索が進まないときは、[CoverageGuided](08-targeted.md#コードカバレッジで探索する)を試してください。

```sh
go test -count=1 -run '^TestQueue$' -cover -coverpkg=./... -pbt.coverage -pbt.checks=10000
```

`-coverpkg` でテスト対象のパッケージを選びます。
カバレッジのカウンターはプロセス全体のものなので、プロパティを単独で実行し、並行するテストを避けてください。
カバレッジによる誘導はオラクルの代わりにはならず、プロパティにはアサーションが引き続き必要です。

## 失敗を調べる

JSONの `failures[].messages` と `failures[].stateful` を読み、何が失敗し、どのコマンドが実行されたかを確かめます。
`testdata/pbt` の下の保存したケースは残し、`failures[].reproduce` のコマンドを実行してください。
特定の保存したケースを再実行するには `-pbt.replay=FILE` を使います。
Go、pbt、プロジェクトのバージョンを記録しておきます。
生成器が変わると、保存した選択の意味が変わることがあるからです。

修正後は `saved_cases` で該当するファイルを探し、`status` が `passes` になったことを確かめます。
`stale` も確認してください。
`true` なら、再実行の取り出しが保存済みのコメントと食い違っています。
修正の確認には、元の入力を取り出して明示的にテストしてください。

欠陥を調べやすくなるなら、最小の入力を通常の回帰テストに書き足します。
プロパティのアサーションは、`pbt.TB` を受け取るヘルパーに移してください。
`*pbt.T` と `*testing.T` はどちらもこのインターフェースを満たすので、プロパティと、入力をリテラルで持つテストが同じオラクルを呼べます。

<!-- snippet: agents_test.go#shared-oracle -->

リテラルは、失敗を最初に見つけた実行のJSONの報告にある `failures[].draws[].go` から写します。
回帰テストが、変更していないコードで失敗することを確かめます。
テストスイートでは、ループが1つずれたreverseを使ってこの確認を残します。
プロパティは `CheckFails` で実行します。
回帰テストはプロパティを実行せず、ヘルパーを直接呼ぶので、`pbt.TB` を実装するレコーダーを渡します。
両方が同じメッセージを報告しなければなりません。

<!-- snippet: agents_test.go#shared-oracle-mutant -->

テストスイートでは、このプロパティを `ReportJSON` を付けても実行します。
`CheckFails` の報告は `"expect": "failure"` を持ち、`failures` には `Check` の報告と同じ取り出しが入ります。

<!-- snippet: agents_test.go#draw-go-expression -->

報告には次の取り出しが入ります。

```json
{"label":"xs","generator":"SliceOf(Int())","value":"[]int{1}","depth":0,"go":"[]int{1}","go_reason":""}
```

`go` は、プロパティが受け取った値を型付きで表す式です。
たとえばテキストの報告が `-3` と表示する値は、`int8(-3)` になります。
pbtは `Draw` が返る時点で式を書くので、プロパティが取り出したスライスをその場でソートしても、取り出したときの順序が残ります。
報告の上限で切り詰めることもありません。
`go` が `null` のときは、`go_reason` が理由を示します。
入れ子の取り出し、名前付きの型、有限でない浮動小数点数のほか、[機械可読の出力](04-properties.md#機械可読の出力)に挙げた理由があります。
そうした値は `value` を手がかりに自分で書いてください。
後から再実行したときの報告には再実行した値が入るので、ジェネレーターを変えた後は元の入力と異なります。

`pbt.TB` には、レコーダーを小さく保てるように `Helper`、`Name`、`Logf`、`Errorf` だけが含まれます。
これを受け取るヘルパーは、`t.Errorf` で失敗を報告してから `return` します。
`return` で抜けるのはヘルパーだけで、プロパティやテストは呼び出しの後も続きます。
ヘルパーの呼び出しを最後の文にするか、呼び出し側が確かめる `bool` を返してください。
ヘルパーに `Fatalf` や `Cleanup` が必要なら、代わりに小さなインターフェースを宣言します。
そのヘルパーに使うレコーダーも、追加したメソッドを実装する必要があります。

<!-- snippet: agents_test.go#fatal-helper -->

この形が使えるのは、オラクルが取り出した入力だけに依存する場合です。
システムが返したIDの1つを取り出すプロパティや、ステートフルなテストのように、後の取り出しがテスト対象のシステムの状態に依存するプロパティには向きません。
そうした失敗は保存したケースのまま残して再実行し、失敗した筋書きの回帰テストは手で書いてください。

`saved_cases[].stale` が `false` でも、リテラルのテストは残してください。
`HealthStale` は、保存したファイルにある取り出しのコメントと、再実行での取り出しを比べます。
pbtは各コメントを2,000バイトで切り詰め、この検査は表示が安定しない取り出しを飛ばします。
ポインター、関数、チャネル、独自のフォーマッター、NaNのマップのキー、100段以上入れ子になったコンテナーが該当します。
生成器が変わった後は、違いが切り詰めた先や飛ばした取り出しにあると、`stale` が `false` のまま、再実行が別の入力を試すことがあります。
リテラルは生成器に依存しないので、元の入力を試し続けます。

逐次のステートフルテストの失敗では、[Causality](05-stateful.md#失敗を招いた手を探す)が、失敗を起こりやすくした手前のコマンドを示唆します。
標本から得た割合は調査の手がかりであって、それだけで原因を確定するものではありません。

| 判定 | 兆候 | 次の行動 |
| --- | --- | --- |
| 本物のバグ | 妥当な入力が、記録した契約と矛盾する結果を返す | 再現手順を残し、食い違いを報告する。実装の修正は、依頼された範囲に限る |
| テストのバグ | 生成器が事前条件を破る、モデルが状態を漏らす、比較がドキュメントにない規則を前提にしている | その誤りだけを正し、理由を記録して、影響するプロパティを再実行する |
| 意図された振る舞い | ドキュメントか既存のテストが、この結果を明示的に許している | 期待を契約に合わせ、ドキュメントにある振る舞いのテストを残す |
| 環境 | 結果が時計、プラットフォーム、サービス、足りないツール、資源の上限に左右される | 依存を記録し、できるなら制御し、ライブラリの欠陥とみなす前に再実行する |

同じ原因を二度報告しないように、関連する既存の調査結果やissueを確かめてください。
制御した再実行で振る舞いが変わっても、元の観測は残しておきます。
不確かな点は、不確かなまま書きます。

## 通過したテストを広げる

通過した実行が示すのは、生成したケースと、実行したアサーションの範囲だけです。
次に何を変えるかは、その実行が残した証拠から選んでください。

- ラベルとコマンドの統計を見て、欠けている形や状態を探します。重みを変えるか生成器に分岐を足し、もう一度測ります。
- `go test -cover -coverprofile=coverage.out` の後に `go tool cover -func=coverage.out` を実行してコードカバレッジを調べます。到達していない経路を、欠けている入力や操作まで遡ります。
- 同じコードに新しいオラクルを足します。往復の検査は、両方向が同じバグを共有していれば通過してしまいますが、独立したモデルならそれを見つけられることがあります。
- `Assume`、`Filter`、明示的な除外が取り除くものを数えます。除外が、重要なケースを隠していないかを確かめてください。
- 長い入力やプログラムを試すには `-pbt.maxsize` を上げ、生成の手間を見張ります。別のシードも試し、その結果を記録します。
- 変更を重ねても、試す入力やアサーションが改善しなくなったら、プロジェクトの別の部分へ移ります。

## 証拠を残す

失敗を消すために、プロパティを弱めたり削除したりしないでください。
誤ったオラクルを直すのは、契約に基づく証拠があるときだけです。
実行を通すために、保存したケースを削除しないでください。
失敗するテストで欠陥を示すまでは、テスト対象のコードを変えないでください。

バグの報告には、試したバージョン、最小の入力、正確なコマンド、期待した結果、実際の結果を入れます。
期待する振る舞いを求めているドキュメントの文も添えてください。
規則の出典が型や規格なら、その出典を示します。
走らせたケースの数、失敗したプロパティ、切り分けの判定、試していない範囲も報告します。
ほかの人が結果を確かめられるように、再現手順を報告と一緒に残してください。

## 通過したままの変更を確かめる

すべてのテストが通過したまま、試す範囲だけが狭まる変更があります。
保存したケースを削除する変更や、生成器を狭めて一部の入力が現れなくなる変更です。
こうした変更の一部は、pbtのレポートと `testdata/pbt` 以下のファイルに現れます。
確認は別のジョブで行い、ランダムなシードで走らせる普段の実行も続けてください。

この確認では、オラクルが弱くなったことは分かりません。
アサーションを削除したり弱めたりしても、レポートは変わりません。
オラクルは、[プロパティが失敗することを確かめる](#プロパティが失敗することを確かめる)のように変異体で確かめます。
ラベル、クラス、`Cover` のどれも表していない入力の変化も、この確認では分かりません。
プロパティが到達しなければならない割合は、`Cover` と `CheckCoverage` で確かめます。

コマンドはモジュールのルートで実行します。
`BASE` は変更のマージ先のブランチで、コマンドは `BASE` と `HEAD` のマージベースを起点にします。
まず、変更が削除または改名した保存ケースを一覧にします。
この手順ではテストを走らせません。
`:(glob)` を付けると、`**` がルートのパッケージの `testdata/pbt` にも一致します。

```sh
base=$(git merge-base BASE HEAD)
git diff --diff-filter=DR --name-status "$base" HEAD -- ':(glob)**/testdata/pbt/**'
```

次に、テストバイナリがpbtをリンクするパッケージを1つずつ走らせ、パッケージごとにレポートを書きます。
pbtをリンクしないテストバイナリは `-pbt.*` のフラグを受け付けないので、ほかのテストがあるモジュールでは、これらのフラグを付けた `go test ./...` が失敗します。
パッケージごとのレポートが要らない実行では、代わりに[環境変数](04-properties.md#環境変数)でモジュール全体に設定を与えられ、`PBT_SEED=1 PBT_NOSAVE=true go test ./...` のように書きます。
`go test` は各テストバイナリをパッケージのディレクトリで実行するので、`-pbt.json` には絶対パスを渡します。

`go list` が失敗すると、`pbt_packages` は途中までの出力を捨てて、その終了ステータスを返します。
そのため、読み込めないパッケージがあると、この手順はそこで止まります。
`awk` へのパイプラインのままだと `awk` の終了ステータスが返り、パッケージを1つも走らせないか、`go list` が失敗する前に出力したパッケージだけを走らせます。
ループは一覧をいったん変数に代入してから使います。
`$(...)` を回すループは、`set -e` や `pipefail` があっても、中のコマンドの終了ステータスを見ないからです。
`pbt_packages` は、pbtをリンクするテストバイナリが1つもないときにも失敗します。
`go test` が失敗すると `run_reports` は1行を表示し、止まらずに次のパッケージへ進みます。
失敗したプロパティはレポートに記録されるからです。
ビルドできないパッケージは、レポートを残しません。

```sh
pbt_packages() {
  deps=$(go list -test -f '{{.ImportPath}} {{join .Deps " "}}' ./...) || return
  pkgs=$(printf '%s\n' "$deps" |
    awk '$1 ~ /\.test$/ && / go\.ymotongpoo\.com\/pbt( |$)/ { sub(/\.test$/, "", $1); print $1 }') || return
  [ -n "$pkgs" ] || { echo "no test binary links pbt" >&2; return 1; }
  printf '%s\n' "$pkgs"
}
run_reports() { # usage: run_reports DIR
  pkgs=$(pbt_packages) || return
  mkdir -p "$1" || return
  printf '%s\n' "$pkgs" | while read -r pkg; do
    go test -count=1 "$pkg" -pbt.nosave -pbt.seed=1 -pbt.json="$1/$(echo "$pkg" | tr / _).jsonl" ||
      echo "$pkg: go test failed" >&2
  done
}
reports=$(mktemp -d)
run_reports "$reports/head"
```

入力を試さなくなった保存ケースを一覧にします。
`discarded` のケースは `Assume`、`Skip` または生成器に破棄されたものです。
`HealthStale` がこれを警告しますが、`go test` は `-v` か `-json` を付けないと通過したテストのログを表示しないので、状態はレポートから読み取ってください。
`stale` のケースは、保存したコメントと異なる値を取り出して再実行されています。
`invalid` のファイルは、読めなかったか復号できなかったものです。

```sh
jq -r '.test as $t | .saved_cases[]
  | select(.stale or (.status != "passes" and .status != "fails"))
  | "\($t): \(.path): \(.status)\(if .stale then ", stale" else "" end)\(if .error != "" then ": " + .error else "" end)"' \
  "$reports"/head/*.jsonl
```

続いて、どのレポートにも現れない `testdata/pbt` 以下のファイルを一覧にします。
改名や削除をしたテストはディレクトリを残し、その中のファイルはどの実行でも再実行されません。
`saved_cases` のパスはパッケージのディレクトリからの相対パスなので、パッケージごとに突き合わせます。
走らなかったテストや、`NoReplay` か `TestdataDir` を使うテストのファイルも、この一覧に入ります。

```sh
pkgs=$(pbt_packages) && printf '%s\n' "$pkgs" | while read -r pkg; do
  dir=$(go list -f '{{.Dir}}' "$pkg")
  [ -d "$dir/testdata/pbt" ] || continue
  (cd "$dir" && find testdata/pbt -type f | sort) > "$reports/files"
  jq -r '.saved_cases[].path' "$reports/head/$(echo "$pkg" | tr / _).jsonl" | sort -u > "$reports/listed"
  comm -23 "$reports/files" "$reports/listed" | sed "s|^|$pkg: not replayed: |"
done
```

ここまでの3つの手順は、シードに依存しません。
最後の手順では、マージベースのレポートと変更後のレポートを比べます。
次のプログラムを `pbt-compare.jq` としてモジュールのルートに保存してください。

```jq
def expected: .expect == "failure";
def by_test: map(select(expected | not)) | group_by(.test) | map({key: .[0].test, value: .}) | from_entries;
def compare($t; $x; $y):
  (($x.saved_cases[] | select(.status == "passes") | .path) as $p
    | ($y.saved_cases | map(select(.path == $p)) | first) as $now
    | if $now == null then "\($t): saved case \($p) is no longer replayed"
      elif $now.status != "passes" then "\($t): saved case \($p) now \($now.status)"
      else empty end),
  (if $x.status != "passed" or $y.status != "passed" then
     if $x.status != $y.status then "\($t): status \($x.status) -> \($y.status)" else empty end
   else
     [if $x.seed != $y.seed then "seed \($x.seed) -> \($y.seed)" else empty end,
      if $x.statistics.cases != $y.statistics.cases
      then "cases \($x.statistics.cases) -> \($y.statistics.cases)" else empty end,
      if $x.budget_exhausted or $y.budget_exhausted then "budget exhausted" else empty end,
      if ($x.objectives + $y.objectives | length) > 0 then "targeted search" else empty end] as $why
     | if $why != [] then "\($t): statistics not compared (\($why | join(", ")))"
       else
         ($x.statistics.labels | to_entries[] | select($y.statistics.labels[.key] == null)
           | "\($t): label \(.key | @json) not seen (base: \(.value))"),
         ($x.statistics.classes | to_entries[] | select($y.statistics.classes[.key] == null)
           | "\($t): class \(.key | @json) not seen (base: \(.value))"),
         (select($x.discards == 0 and $y.discards > 0) | "\($t): \($y.discards) discards (base: 0)"),
         ($y.statistics.covers | to_entries[]
           | select(.value.verdict == "unmet" and $x.statistics.covers[.key].verdict != "unmet")
           | "\($t): Cover \(.key | @json) unmet with \(.value.hits) hits (base: \($x.statistics.covers[.key].verdict // "absent"))"),
         (($y.health | map(.kind)) - ($x.health | map(.kind)) - ["HealthSlow"] | unique[]
           | "\($t): new \(.) note")
       end
   end);
($base | by_test) as $b | ($head | by_test) as $h
| ($base | map(.test) | unique)[] as $t
| ($b[$t] // [] | length) as $n
| ($h[$t] // [] | length) as $m
| if ($head | any(.test == $t) | not) then "\($t): not run in head"
  elif $m != $n then "\($t): \($n) reports in base, \($m) in head; not compared"
  else range($n) as $i
    | compare(if $n > 1 then "\($t)#\($i + 1)" else $t end; $b[$t][$i]; $h[$t][$i])
  end
```

続いて、マージベースを切り離したworktreeで同じシードとフラグで走らせ、パッケージごとにレポートを比べます。
`base_reports` は実行が失敗してもworktreeを削除し、失敗したときは比較を始めません。

```sh
base_reports() {
  prefix=$(git rev-parse --show-prefix) || return
  git worktree add --detach "$reports/base-tree" "$base" || return
  base_status=0
  (cd "$reports/base-tree/$prefix" && run_reports "$reports/base") || base_status=$?
  git worktree remove --force "$reports/base-tree" || return
  return "$base_status"
}
base_reports && for f in "$reports"/base/*.jsonl; do
  head="$reports/head/$(basename "$f")"
  if [ -f "$head" ]; then
    jq -n -r --slurpfile base "$f" --slurpfile head "$head" -f pbt-compare.jq
  else
    echo "$(basename "$f" .jsonl): no report in head"
  fi
done
```

このプログラムは、レポートをテストの名前で対応させます。
複数の `Check` が同じ名前を共有している場合は、順番に対応させて `TestQueue#2` のように番号を付けます。
起点と変更後でその数が違う場合は比べません。
保存ケースが再実行されなくなったことや、通過しなくなったことは、どのシードでも成り立つ事実です。
それ以外の行は、2つのレポートがどちらも通過し、シードとケースの数が同じで、`Budget` で打ち切られず、標的型探索でもない場合にだけ出ます。
条件を満たさない場合は、どれが違うかを表示します。
両方の実行で失敗するレポートは比べません。

このプログラムは、テストの名前でまとめる前に、`"expect": "failure"` を持つレポートをすべて除きます。
`CheckFails` の呼び出しは、正しく働いているときに `failed` のステータスになります。
そのレポートを退行と見分け、同じテストのほかのレポートの番号をずらさないために除いています。
このフィールドのないレポートは、`Check` のレポートとして扱います。
pbt v0.8.5以前のレポートと、レコーダーを通して実行した意図的なバグのレポートがこれにあたり、プログラムはこれまでどおり比べます。
バグを見つけられなくなった `CheckFails` はテストを失敗にするので、`run_reports` がそのパッケージの `go test failed` の行を表示します。
変更が意図的なバグをレコーダーから `CheckFails` へ移すと、変更後ではフィールドのないレポートが減ります。
その場合、プログラムは2つの件数を表示し、そのテストのレポートを比べません。
このフィールドを持つレポートしかないテストについては、プログラムは1つのことだけを確かめます。
起点で実行され、変更後でレポートを1件も書かないテストは `not run in head` と表示します。

それ以外の行は判定ではなく、観察として扱ってください。
どの行も、振る舞いが変わっていないのに現れることがあります。
新しい取り出しや `Filter` のように、1つのケースが使う乱数の数を変える編集をすると、2つの実行のケースの対応がずれます。
`OneOf` の選択肢の並べ替えのように分布を変えない編集でも、同じ選択から生まれる値は変わります。
観察は1つずつ差分と照らし合わせてください。
このプログラムはカウントの増減を報告しません。
100ケースの実行を2回比べても、本当の減少と偶然の揺れを区別できないからです。
重要な割合には `Cover` と `CheckCoverage` を使ってください。
`Cover` の削除も報告しません。
一部のケースだけが到達する `Cover` は、どのケースも到達しなかった実行ではレポートから消えるからです。
`Cover` の削除は、テストの差分で確かめてください。
`CoverageGuided` を使うプロパティと、並列実行の結果から求めるラベルは、同じシードでも結果が変わるので対象から外します。

次の例の変更では、`TestOld` を改名し、`TestGone` の保存ケースを削除し、保存した入力が `n = 900` の `TestHalf` に `t.Assume(n < 500)` を加え、`TestSum` の生成器を `IntRange(-100, 100)` から `IntRange(0, 100)` に変えています。
4つの手順の出力は次のとおりです。
ファイル名とカウントは、モジュールとシードによって変わります。

```text
D	sub/testdata/pbt/TestGone/4b0c8b18a092bd302b33376d232f9077
TestHalf: testdata/pbt/TestHalf/d9f939e9005cceef131e3ca853332d89: discarded
example.com/demo: not replayed: testdata/pbt/TestOld/5482aeba1b9f728171bfffca4c14fdd7
TestOld: not run in head
TestSum: label "negative" not seen (base: 84)
TestGone: saved case testdata/pbt/TestGone/4b0c8b18a092bd302b33376d232f9077 is no longer replayed
TestHalf: saved case testdata/pbt/TestHalf/d9f939e9005cceef131e3ca853332d89 now discarded
TestHalf: 7 discards (base: 0)
TestHalf: new HealthStale note
```

ラベル `negative` が消えたのは、生成器が負の数を作らなくなったからです。
差分を見ればそれが確かめられます。
狭まった入力でもまだ契約を試せているかを検討してください。
