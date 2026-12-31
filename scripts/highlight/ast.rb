# frozen_string_literal: true

require 'json'
require 'prism'

# 字句解析器のコードを、Go 版 (internal/highlight/rubyast) が実行できる構文木のデータに変換します。
# 定数は、書き出すときの値に置き換えます。
class SyntaxTreeExporter
  Unsupported = Class.new StandardError

  def initialize
    @files = {}
    # 規則から呼び出されるクラスメソッド
    @class_calls = {}
  end

  # 変換した定数のうち、クラスで共有する配列、集合、ハッシュ
  def start_pool
    @pool = []
    @pool_index = {}.compare_by_identity
  end

  private

  # 以下は、書き出す字句解析器の種類ごとに定義する。

  # 字句解析器のクラスかどうか
  def lexer?(value) = raise(NotImplementedError)

  # Go 版で字句解析器のクラスを探すための名前
  def short_name(klass) = raise(NotImplementedError)

  # 字句解析器のクラスの外で、定数を探す場所
  def scopes = []

  def parse file
    @files[file] ||= Prism.parse_file(file).value
  end

  def find node, acc = [], &block
    acc << node if block.call node
    node.compact_child_nodes.each {|child| find child, acc, &block }
    acc
  end

  def lines node
    [node.location.start_line, node.location.end_line]
  end

  def method_body klass, method
    file, line = method.source_location
    definition = find(parse file) {|n| Prism::DefNode === n && n.location.start_line == line }[0]
    return (method.arity == 0 ? [[], ['var', "@#{method.name}"]] : nil) unless definition # attr_reader など
    context = Context.new ->(source) { evaluate_in klass, source }, class_level: (Method === method)
    [(parameters definition.parameters, context), (encode definition.body, context)]
  end

  def evaluate_in klass, source
    source = source.gsub 'self.class::', ''
    candidates = [klass, *scopes]
    begin
      candidates.shift.class_eval source
    rescue NameError
      candidates.empty? ? raise : retry
    end
  end

  def parameter_names block
    return [] unless (node = block.parameters&.parameters)
    node.requireds.map(&:name) + node.optionals.map(&:name)
  end

  # 引数は [名前, 既定値 (なければ省略)] の配列にする。rest は「*」、キーワード引数は「名前:」と書く
  def parameters node, context
    return [] unless node
    list = node.requireds.map {|n| [n.name] }
    list += node.optionals.map {|n| [n.name, (encode n.value, context)] }
    list << ['*'] if node.rest
    list += node.keywords.map {|n| ["#{n.name}:", (encode n.value, context)] }
    list.each {|name, *| context.bind name.to_s.delete(':').to_sym }
    list
  end

  # ブロックやメソッドの中で束縛されている局所変数と、定数を評価する方法
  class Context
    attr_reader :class_level

    def initialize evaluator, class_level: false
      @evaluator = evaluator
      @class_level = class_level
      @bound = {}
    end

    def bind(name) = @bound[name] = true

    def alias name, constant
      return unless (evaluate constant).instance_of? Module
      evaluator = @evaluator
      @evaluator = ->(source) { evaluator.call "#{name} = #{constant}; #{source}" }
      true
    end

    def bound?(name) = @bound.key?(name)
    def evaluate(source) = @evaluator.call(source)
  end

  def dynamic? node, context
    case node
    when Prism::LocalVariableReadNode then return context.bound? node.name
    when Prism::InstanceVariableReadNode, Prism::GlobalVariableReadNode, Prism::SelfNode, Prism::NumberedReferenceReadNode, Prism::BackReferenceReadNode
      return true
    when Prism::CallNode then return true unless node.receiver
    end
    node.compact_child_nodes.any? {|child| dynamic? child, context }
  end

  def literal value
    case value
    when nil, true, false, Integer then value
    when Symbol then ['s', value.to_s]
    when String then ['s', value]
    when Regexp then ['re', value.source, value.options & 7]
    when Range then ['range', (literal value.begin), (literal value.end), value.exclude_end?]
    when Set, Array, Hash
      ['k', (@pool_index[value] ||= begin
        index = @pool.size
        @pool << nil
        @pool[index] = case value
        when Hash then hash_literal value
        else [Set === value ? 'set' : 'arr', value.map {|v| literal v }]
        end
        index
      end)]
    when Class, Module
      if lexer? value then ['lexer', (short_name value)]
      elsif value.respond_to? :qualname then ['tok', value.qualname]
      else ['const', value.name]
      end
    else
      raise Unsupported, "literal #{value.class}" unless value.respond_to? :qualname
      ['tok', value.qualname]
    end
  end

  def hash_literal value
    data = ['hash', value.map {|k, v| [(literal k), (literal v)] }, (literal value.default)]
    data << (block_of value.default_proc) if value.default_proc
    data
  end

  # 値がないときに値を作るブロック (Hash.new に渡したもの)
  def block_of callback
    file, line = callback.source_location
    block = find(parse file) {|n| Prism::BlockNode === n && n.location.start_line == line }[0]
    context = Context.new ->(source) { callback.binding.eval source }
    params = parameter_names block
    params.each {|name| context.bind name }
    [params, (encode block.body, context)]
  end

  def static_array node, context
    literal context.evaluate (node.opening ? node.slice : "[#{node.slice}]")
  end

  def encode_all nodes, context
    nodes.map {|node| encode node, context }
  end

  def encode node, context
    case node
    when nil then nil
    when Prism::StatementsNode then node.body.size == 1 ? (encode node.body[0], context) : ['seq', *(encode_all node.body, context)]
    when Prism::ParenthesesNode, Prism::EmbeddedStatementsNode then encode((node.is_a?(Prism::EmbeddedStatementsNode) ? node.statements : node.body), context)
    when Prism::NilNode then nil
    when Prism::TrueNode then true
    when Prism::FalseNode then false
    when Prism::IntegerNode then node.value
    when Prism::StringNode, Prism::SymbolNode then ['s', node.unescaped]
    when Prism::RegularExpressionNode then literal context.evaluate node.slice
    when Prism::InterpolatedRegularExpressionNode
      return literal context.evaluate node.slice unless dynamic? node, context
      options = (node.ignore_case? ? 1 : 0) | (node.extended? ? 2 : 0) | (node.multi_line? ? 4 : 0)
      ['dre', options, *(encode_all node.parts, context)]
    when Prism::InterpolatedStringNode, Prism::InterpolatedSymbolNode then ['dstr', *(encode_all node.parts, context)]
    when Prism::ConstantReadNode, Prism::ConstantPathNode
      begin
        literal context.evaluate node.slice
      rescue NameError => e
        # Rouge 側の誤り。実行したときに失敗する
        ['raise', e.message]
      end
    when Prism::ArrayNode
      # 「*値」だけの配列は、値が配列ならそのまま使える
      return encode node.elements[0].expression, context if node.elements.size == 1 && Prism::SplatNode === node.elements[0]
      # 書き換えられることがあるので、使うたびに複製する
      return ['copy', (static_array node, context)] unless (dynamic? node, context) || node.elements.empty?
      ['arr', *(encode_all node.elements, context)]
    when Prism::HashNode, Prism::KeywordHashNode
      ['hash', *node.elements.map {|assoc| [(encode assoc.key, context), (encode assoc.value, context)] }]
    when Prism::RangeNode then ['range', (encode node.left, context), (encode node.right, context), node.exclude_end?]
    when Prism::LocalVariableReadNode
      (context.bound? node.name) ? ['var', node.name] : (literal context.evaluate node.name.to_s)
    when Prism::LocalVariableWriteNode, Prism::InstanceVariableWriteNode
      # モジュールに別名を付けているだけなら、変数を使わずに定数を調べる
      return if Prism::ConstantReadNode === node.value && (context.alias node.name, node.value.slice)
      context.bind node.name
      ['set', node.name, (encode node.value, context)]
    when Prism::LocalVariableOrWriteNode, Prism::InstanceVariableOrWriteNode
      context.bind node.name
      ['or', ['var', node.name], ['set', node.name, (encode node.value, context)]]
    when Prism::CallOperatorWriteNode
      target = encode node.receiver, context
      ['call', target, node.write_name, [['call', ['call', target, node.read_name, []], (operator node), [(encode node.value, context)]]]]
    when Prism::LocalVariableOperatorWriteNode, Prism::InstanceVariableOperatorWriteNode
      context.bind node.name
      ['set', node.name, ['call', ['var', node.name], (operator node), [(encode node.value, context)]]]
    when Prism::IndexOperatorWriteNode
      target = [(encode node.receiver, context), (encode node.arguments.arguments[0], context)]
      ['call', target[0], '[]=', [target[1], ['call', ['call', target[0], '[]', [target[1]]], (operator node), [(encode node.value, context)]]]]
    when Prism::MultiWriteNode
      ['mset', (targets node.lefts, context), (encode node.value, context)]
    when Prism::ForNode
      names = targets (Prism::MultiTargetNode === node.index ? node.index.lefts : [node.index]), context
      ['for', names, (encode node.collection, context), (encode node.statements, context)]
    when Prism::InstanceVariableReadNode, Prism::GlobalVariableReadNode then ['var', node.name]
    when Prism::NumberedReferenceReadNode then ['nth', node.number]
    when Prism::BackReferenceReadNode then ['back', node.name]
    when Prism::SelfNode then ['self']
    when Prism::IfNode then ['if', (encode node.predicate, context), (encode node.statements, context), (encode (alternative node), context)]
    when Prism::UnlessNode then ['if', (encode node.predicate, context), (encode (alternative node), context), (encode node.statements, context)]
    when Prism::ElseNode then encode node.statements, context
    when Prism::AndNode then ['and', (encode node.left, context), (encode node.right, context)]
    when Prism::OrNode then ['or', (encode node.left, context), (encode node.right, context)]
    when Prism::WhileNode then ['while', (encode node.predicate, context), (encode node.statements, context)]
    when Prism::UntilNode then ['while', ['call', (encode node.predicate, context), '!', []], (encode node.statements, context)]
    when Prism::CaseNode
      subject = encode node.predicate, context
      branches = node.conditions.map {|c| [(encode_all c.conditions, context), (encode c.statements, context)] }
      ['case', subject, branches, (encode (alternative node), context)]
    when Prism::ReturnNode
      values = encode_all (node.arguments&.arguments || []), context
      ['return', values.size > 1 ? ['arr', *values] : values[0]]
    when Prism::NextNode then ['next', (encode node.arguments&.arguments&.first, context)]
    when Prism::BreakNode then ['break']
    when Prism::BeginNode
      # rescue は、字句解析器を推測するときと、文字列が UTF-8 でないときにしか使われないため、取り除く
      encode node.statements, context
    when Prism::DefinedNode then ['defined', (encode node.value, context)]
    when Prism::SuperNode, Prism::ForwardingSuperNode then ['super']
    when Prism::CallNode then encode_call node, context
    else raise Unsupported, "#{node.class.name[/\w+\z/]} at line #{node.location.start_line}: #{node.slice[0, 60]}"
    end
  end

  # 多重代入の左辺の変数名
  def targets nodes, context
    nodes.map do |target|
      context.bind target.name
      target.name
    end
  end

  # else や elsif の節 (Prism の版によって名前が異なる)
  def alternative node
    %i(subsequent else_clause consequent).each {|name| return node.send name if node.respond_to? name }
  end

  def operator node
    (node.respond_to? :binary_operator) ? node.binary_operator : node.operator
  end

  def encode_call node, context
    # 開発用の出力は取り除く
    return if node.receiver.nil? && node.name == :puts
    return ['raise', 'invalid state'] if node.receiver.nil? && %i(raise raise_inspect).include?(node.name)
    args = node.arguments&.arguments || []
    receiver = node.receiver
    if receiver && !(dynamic? node, context) && !(Prism::BlockNode === node.block) && (static? receiver, context)
      value = context.evaluate node.slice
      # constants を定義していないクラスでは Module#constants (シンボルの配列) が呼ばれ、文字列とは一致しない
      value = [] if node.name == :constants && Symbol === value.first
      # 作られたオブジェクトは共有できないので、実行するときに作る
      return node.name == :new ? ['copy', (literal value)] : (literal value) unless library_object? value
    end
    @class_calls[node.name] = true if (receiver.is_a? Prism::CallNode) && receiver.name == :class
    @class_calls[node.name] = true if (receiver.nil? || (Prism::SelfNode === receiver)) && context.class_level
    @class_calls[node.name] = true if receiver && !(dynamic? receiver, context)
    target = case receiver
    when nil then ['self']
    when Prism::ArrayNode then (encode receiver, context).then {|it| it[0] == 'copy' ? it[1] : it }
    else encode receiver, context
    end
    encoded = ['call', target, node.name, (encode_all args, context)]
    case node.block
    when Prism::BlockNode
      params = parameter_names node.block
      params.each {|name| context.bind name }
      encoded << [params, (encode node.block.body, context)]
    when Prism::BlockArgumentNode then encoded << (encode node.block.expression, context)
    end
    encoded << nil if encoded.size == 4 && node.safe_navigation?
    encoded << true if node.safe_navigation?
    encoded
  end

  def static? node, context
    context.evaluate node.slice
    true
  rescue StandardError, SyntaxError
    false
  end

  def library_object? value
    !(Hash === value) && value.class.name.start_with?('Rouge::', 'CodeRay::')
  end
end
